# Small helpers so we don't have to remember long commands.
# .PHONY tells make these are command names, not files.
.PHONY: build test vet fmt up down

build:
	go build ./...

test:
	go test ./...

vet:
	go vet ./...

# Lists files that gofmt would change. Empty output means everything is formatted.
fmt:
	gofmt -l .

# Docker Compose file arrives in a later checkpoint.
up:
	docker compose -f deploy/docker-compose.yml up -d

down:
	docker compose -f deploy/docker-compose.yml down
