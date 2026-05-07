.PHONY: all build test lint clean fmt proto sqlc gen run

all: build

build:
	go build -o bin/api ./cmd/api

test:
	go test -v -race ./...

test-unit:
	go test -v -short ./...

test-e2e:
	go test -v -tags=e2e ./tests/e2e/...

lint:
	golangci-lint run ./...

clean:
	rm -rf bin/
	rm -rf internal/db/sqlc/

fmt:
	go fmt ./...

# gRPC / Protobuf
proto:
	buf generate

# SQL 代码生成
sqlc:
	sqlc generate

# 生成所有代码
gen: proto sqlc

# 运行开发服务器
run:
	go run ./cmd/api

# 数据库迁移（需要设置 DATABASE_URL）
migrate-up:
	migrate -path migrations -database "$$DATABASE_URL" up

migrate-down:
	migrate -path migrations -database "$$DATABASE_URL" down 1

# 代码统计
stats:
	@echo "Go files:" && find . -name "*.go" -not -path "./vendor/*" | wc -l
	@echo "Test files:" && find . -name "*_test.go" -not -path "./vendor/*" | wc -l
	@echo "SQL files:" && find . -name "*.sql" | wc -l
