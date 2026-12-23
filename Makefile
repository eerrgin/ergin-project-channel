.PHONY: run test lint compose-up compose-down load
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
load:
	k6 run load/k6.js
