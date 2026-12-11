COMPOSE := docker compose -f deploy/compose.yml

.PHONY: up down lint test update

up:
	mkdir -p -m 2770 data/logs
	LOG_GID=$$(stat -c '%g' data/logs) $(COMPOSE) up --build -d

down:
	$(COMPOSE) down

lint:
	golangci-lint run ./...
	go vet ./...

test:
	go test ./...

update:
	go get -u -t ./...
	go mod tidy
