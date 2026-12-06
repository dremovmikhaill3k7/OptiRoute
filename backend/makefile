.PHONY: migrate-up migrate-create migrate-force migrate-down migrate-version run-dev run-prod

MIGRATIONS_DIR ?= ./migrations
N ?= 1

include .env

migrate-create:
	@(test -n "$(name)") || (echo "Ошибка: укажите имя миграции или БД" && exit 1)
	migrate create -ext sql -dir $(MIGRATIONS_DIR) -seq $(name)

migrate-up:
	migrate -path $(MIGRATIONS_DIR) -database "$(DB_URL)" up

migrate-down:
	migrate -path $(MIGRATIONS_DIR) -database "$(DB_URL)" down $(N)

migrate-force:
	@(test -n "$(version)" && test -n "$(DB_URL)") || (echo "Ошибка: укажите имя миграции или БД" && exit 1)
	migrate -path $(MIGRATIONS_DIR) -database "$(DB_URL)" force $(version)

migrate-version:
	migrate -path $(MIGRATIONS_DIR) -database "$(DB_URL)" version

run-dev:
	docker compose -f ../docker-compose.yml up --build

run-prod:
	docker compose -f ../docker-compose.yml up -d --build
