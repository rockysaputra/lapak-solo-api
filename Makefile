BIN := ./bin/api
CMD := ./cmd/api

.PHONY: build run dev test typecheck tidy

build:
	go build -o $(BIN) $(CMD)

run: build
	$(BIN)

dev:
	air

test:
	go test ./...

typecheck:
	go vet ./...

tidy:
	go mod tidy
