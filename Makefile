# CICD console — build & run helpers. Run from the repo root.

.PHONY: dev-server dev-web build test clean

# Dev: backend on :8080 (run web separately with `make dev-web`)
dev-server:
	cd server && go run ./cmd/api -data ../data -db ../data/cicd.db

dev-web:
	cd web && npm run dev

test:
	cd server && go test ./...

# Prod: build SPA, copy into the embed package, build a single binary with -tags prod.
build:
	cd web && npm run build
	rm -rf server/internal/webembed/dist
	cp -R web/dist server/internal/webembed/dist
	cd server && go build -tags prod -o bin/cicd-api ./cmd/api
	@echo "运行: ./server/bin/cicd-api -prod -data data -db data/cicd.db"

clean:
	rm -rf server/bin server/internal/webembed/dist web/dist data/cicd.db data/cicd.db-*
