.PHONY: test vet fmt web

export PATH := /opt/homebrew/bin:$(PATH)

test:
	TEST_DATABASE_ADMIN_URL=$${TEST_DATABASE_ADMIN_URL:-postgres://localhost:5432/postgres?sslmode=disable} go test -race -count=1 $$(go list ./... | grep -v /apps/web/)

vet:
	go vet ./...

fmt:
	gofmt -w $$(find . -name '*.go' -not -path './.git/*')

web:
	cd apps/web && npm test && npm run typecheck && npm run lint && npm run build
