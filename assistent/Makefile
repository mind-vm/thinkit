.PHONY: help gen lint test

help: ## diese Übersicht
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | sed 's/:.*##/\t/' | expand -t 14

gen: ## Protos neu erzeugen, vorher pnpm install in ../examples/assistent-app/web
	buf lint
	buf generate

lint: ## Format und go vet
	@test -z "$$(gofmt -l *.go attrappe)" || (gofmt -l *.go attrappe; exit 1)
	go vet ./...

test: ## Tests, ASSISTENT_TEST_DSN zeigt auf ein Postgres, in dem man Datenbanken anlegen darf
	@test -n "$$ASSISTENT_TEST_DSN" || (echo 'ASSISTENT_TEST_DSN fehlt'; exit 1)
	go test ./...
	GPY_PROZESSE=2 go test ./... # Skripte in eigenen Prozessen
