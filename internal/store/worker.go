package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type DeliveryJob struct {
	TenantID, DeliveryID, EventID, EndpointID, LeaseToken, URL string
	Payload, SecretCiphertext                                  []byte
	Attempt                                                    int
}

// ClaimDelivery creates the attempt and lease atomically, then closes the transaction before HTTP work.
func (s *Store) ClaimDelivery(ctx context.Context, lease time.Duration, maxAttempts int) (DeliveryJob, error) {
	var job DeliveryJob
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return job, err
	}
	defer tx.Rollback(ctx)
	job.LeaseToken, err = randomID()
	if err != nil {
		return job, err
	}
	_, err = tx.Exec(ctx, `WITH expired AS (
	 SELECT id,tenant_id,attempts FROM deliveries WHERE state='running' AND lease_until<=now() FOR UPDATE SKIP LOCKED
	), closed AS (
	 UPDATE attempts a SET finished_at=now(),duration_ms=GREATEST(0,(extract(epoch FROM (now()-a.started_at))*1000)::bigint),sanitized_error='worker lease expired'
	 FROM expired x WHERE a.delivery_id=x.id AND a.number=x.attempts AND a.finished_at IS NULL
	)
	UPDATE deliveries d SET state=CASE WHEN d.attempts>=LEAST(d.max_attempts,$1) THEN 'dead' ELSE 'retrying' END,
	 next_attempt_at=now(),lease_until=NULL,lease_token=NULL FROM expired x WHERE d.id=x.id`, maxAttempts)
	if err != nil {
		return job, err
	}
	err = tx.QueryRow(ctx, `WITH candidate AS (
	 SELECT id FROM deliveries
	 WHERE state IN ('pending','retrying') AND next_attempt_at <= now() AND attempts < LEAST(max_attempts,$2)
	 ORDER BY next_attempt_at,created_at,id
		LIMIT 1 FOR UPDATE SKIP LOCKED
	), claimed AS (
	 UPDATE deliveries d SET state='running',attempts=d.attempts+1,lease_until=now()+$3::interval,lease_token=$1
	 FROM candidate c WHERE d.id=c.id
	 RETURNING d.id::text,d.tenant_id::text,d.event_id::text,d.endpoint_id::text,d.attempts
	)
	SELECT c.id,c.tenant_id,c.event_id,c.endpoint_id,c.attempts,e.url,e.secret_ciphertext,v.payload
	FROM claimed c JOIN endpoints e ON e.id=c.endpoint_id AND e.tenant_id=c.tenant_id
	JOIN events v ON v.id=c.event_id AND v.tenant_id=c.tenant_id`, job.LeaseToken, maxAttempts, lease.String()).Scan(&job.DeliveryID, &job.TenantID, &job.EventID, &job.EndpointID, &job.Attempt, &job.URL, &job.SecretCiphertext, &job.Payload)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err = tx.Exec(ctx, `WITH expired AS (
		 SELECT id,tenant_id,attempts FROM deliveries WHERE state='running' AND lease_until<=now() FOR UPDATE SKIP LOCKED
		), closed AS (
		 UPDATE attempts a SET finished_at=now(),duration_ms=GREATEST(0,(extract(epoch FROM (now()-a.started_at))*1000)::bigint),sanitized_error='worker lease expired'
		 FROM expired x WHERE a.delivery_id=x.id AND a.number=x.attempts AND a.finished_at IS NULL
		)
		UPDATE deliveries d SET state=CASE WHEN d.attempts>=LEAST(d.max_attempts,$1) THEN 'dead' ELSE 'retrying' END,
		 next_attempt_at=now(),lease_until=NULL,lease_token=NULL FROM expired x WHERE d.id=x.id`, maxAttempts); err != nil {
			return job, err
		}
		if err = tx.Commit(ctx); err != nil {
			return job, err
		}
		return DeliveryJob{}, nil
	}
	if err != nil {
		return job, err
	}
	if job.URL == "" || len(job.Payload) > 1<<20 || len(job.SecretCiphertext) == 0 {
		return job, errors.New("claimed delivery has invalid endpoint or event data")
	}
	attemptID, err := randomID()
	if err != nil {
		return job, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO attempts(id,tenant_id,delivery_id,number) VALUES($1,$2,$3,$4)`, attemptID, job.TenantID, job.DeliveryID, job.Attempt); err != nil {
		return job, err
	}
	if err = tx.Commit(ctx); err != nil {
		return job, err
	}
	return job, nil
}

// CompleteDelivery is lease-fenced; stale workers cannot overwrite a newer claim.
func (s *Store) ReplayDelivery(ctx context.Context, tenantID, deliveryID, actor string) (string, error) {
	if len(actor) == 0 || len(actor) > 200 {
		return "", errors.New("invalid replay actor")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var eventID, endpointID, state string
	err = tx.QueryRow(ctx, `SELECT event_id::text,endpoint_id::text,state FROM deliveries WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, deliveryID).Scan(&eventID, &endpointID, &state)
	if err != nil {
		return "", err
	}
	if state != "dead" {
		return "", errors.New("delivery is not eligible for replay")
	}
	newID, err := randomID()
	if err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO deliveries(id,tenant_id,event_id,endpoint_id,source_delivery_id) VALUES($1,$2,$3,$4,$5)`, newID, tenantID, eventID, endpointID, deliveryID); err != nil {
		return "", err
	}
	auditID, err := randomID()
	if err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO delivery_replays(id,tenant_id,delivery_id,actor) VALUES($1,$2,$3,$4)`, auditID, tenantID, deliveryID, actor); err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `UPDATE deliveries SET replay_count=replay_count+1 WHERE tenant_id=$1 AND id=$2`, tenantID, deliveryID); err != nil {
		return "", err
	}
	return newID, tx.Commit(ctx)
}

func (s *Store) CompleteDelivery(ctx context.Context, job DeliveryJob, status int, duration time.Duration, sanitizedErr string, retryAt time.Time, terminal bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var currentLease string
	err = tx.QueryRow(ctx, `SELECT lease_token::text FROM deliveries WHERE tenant_id=$1 AND id=$2 AND state='running' FOR UPDATE`, job.TenantID, job.DeliveryID).Scan(&currentLease)
	if err != nil {
		return err
	}
	if currentLease != job.LeaseToken {
		return errors.New("delivery lease lost")
	}
	var attemptID string
	err = tx.QueryRow(ctx, `SELECT id::text FROM attempts WHERE tenant_id=$1 AND delivery_id=$2 AND number=$3 AND finished_at IS NULL`, job.TenantID, job.DeliveryID, job.Attempt).Scan(&attemptID)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE attempts SET finished_at=now(),http_status=NULLIF($2,0),duration_ms=$3,sanitized_error=NULLIF($4,'') WHERE id=$1`, attemptID, status, duration.Milliseconds(), sanitize(sanitizedErr)); err != nil {
		return err
	}
	state := "retrying"
	if status >= 200 && status < 300 && sanitizedErr == "" {
		state = "succeeded"
	} else if terminal {
		state = "dead"
	}
	tag, err := tx.Exec(ctx, `UPDATE deliveries SET state=$4,next_attempt_at=$5,lease_until=NULL,lease_token=NULL WHERE tenant_id=$1 AND id=$2 AND lease_token=$3 AND state='running'`, job.TenantID, job.DeliveryID, job.LeaseToken, state, retryAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("delivery lease lost")
	}
	return tx.Commit(ctx)
}

func sanitize(s string) string {
	if len(s) > 256 {
		s = s[:256]
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < ' ' && r != '	' {
			r = ' '
		}
		b.WriteRune(r)
	}
	return b.String()
}
