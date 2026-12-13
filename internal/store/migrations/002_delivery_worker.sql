ALTER TABLE deliveries
    DROP CONSTRAINT IF EXISTS deliveries_event_id_endpoint_id_key,
    ADD COLUMN IF NOT EXISTS source_delivery_id uuid;
ALTER TABLE deliveries
    ADD CONSTRAINT deliveries_tenant_id_id_key UNIQUE (tenant_id, id);
ALTER TABLE deliveries
    ADD CONSTRAINT deliveries_source_tenant_fk
    FOREIGN KEY (tenant_id, source_delivery_id)
    REFERENCES deliveries(tenant_id, id);
ALTER TABLE deliveries
    ADD COLUMN IF NOT EXISTS next_attempt_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN IF NOT EXISTS lease_until timestamptz,
    ADD COLUMN IF NOT EXISTS lease_token uuid,
    ADD COLUMN IF NOT EXISTS max_attempts integer NOT NULL DEFAULT 8 CHECK (max_attempts BETWEEN 1 AND 100),
    ADD COLUMN IF NOT EXISTS replay_count integer NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS deliveries_due_idx ON deliveries(next_attempt_at, created_at)
    WHERE state IN ('pending', 'retrying');
CREATE INDEX IF NOT EXISTS deliveries_lease_idx ON deliveries(lease_until)
    WHERE state = 'running';

CREATE TABLE IF NOT EXISTS delivery_replays (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL,
    delivery_id uuid NOT NULL,
    actor text NOT NULL CHECK (length(actor) BETWEEN 1 AND 200),
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, delivery_id) REFERENCES deliveries(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS delivery_replays_tenant_delivery_idx
    ON delivery_replays(tenant_id, delivery_id, created_at DESC);
