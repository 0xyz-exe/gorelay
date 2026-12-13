FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/gorelay .

FROM alpine:3.22
RUN addgroup -S gorelay && adduser -S -G gorelay gorelay
COPY --from=build /out/gorelay /usr/local/bin/gorelay
USER gorelay
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/gorelay"]
