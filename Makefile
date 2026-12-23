.DEFAULT_GOAL := help

MIGRATIONS_DIR := internal/database/migrations

.PHONY: help install-tools migrate-new sqlc sqlc-diff sqlc-vet swagger api-client restart-backend restart-frontend

help: ## Show available commands
	@awk 'BEGIN {FS = ":.*##"} /^[a-zA-Z0-9_-]+:.*##/ { printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

install-tools: ## Install development tools (nexs-swag)
	go install github.com/fsvxavier/nexs-swag/cmd/nexs-swag@latest
	npm --prefix web install --save-dev @openapitools/openapi-generator-cli
	npm --prefix web install axios

migrate-new: ## Create a new SQL migration (usage: make migrate-new name=create_users)
	$(if $(name),,$(error name is required, e.g. make migrate-new name=create_users))
	goose -dir $(MIGRATIONS_DIR) -s create $(name) sql

sqlc: ## Generate Go code from SQL queries
	sqlc generate

sqlc-diff: ## Check differences between generated code and SQL queries
	sqlc diff

sqlc-vet: ## Validate SQL queries
	sqlc vet

swagger: ## Generate Swagger documentation in YAML format
	nexs-swag init -d ./internal/api -o ./docs -ot yaml

api-client: ## Generate TypeScript Axios API client from Swagger spec
	cd web && npx openapi-generator-cli generate \
	-i ../docs/openapi.yaml \
		-g typescript-axios \
		-o src/lib/api \
		--global-property=apiDocs=false,modelDocs=false,apiTests=false,modelTests=false \
		--ignore-file-override=./openapi-generator.ignore \
		--additional-properties=supportsES6=true,withInterfaces=true,useSingleRequestParameter=true,withSeparateModelsAndApi=true,apiPackage=apis,modelPackage=models

restart-backend: ## Rebuild and restart the backend container
	docker compose up -d --build backend

restart-frontend: ## Rebuild and restart the frontend container (proxy service)
	docker compose up -d --build proxy
