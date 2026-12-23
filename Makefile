.PHONY: run test lint compose-up compose-down migrate load
run:
	go run ./cmd/api
test:
	go test ./...
lint:
	go vet ./...
compose-up:
	docker compose up --build -d
compose-down:
	docker compose down
migrate:
	docker compose exec -T postgres psql -U app -d app < migrations/002_outbox_idempotency.sql
	docker compose exec -T postgres psql -U app -d app < migrations/003_partitioned_job_events.sql
load:
	k6 run load/k6.js
