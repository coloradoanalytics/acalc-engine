.PHONY: build mock ui ui-check test check package test-package fmt clean
PACKAGE_ARGS ?=

ui:
	npm --prefix ui ci
	npm --prefix ui run build

ui-check:
	npm --prefix ui run check

build: ui
	go build -trimpath -o bin/acalc-engine ./cmd/acalc-engine

mock:
	go build -trimpath -o bin/acalc-mock-engine ./cmd/acalc-mock-engine

package:
	python3 scripts/package.py $(PACKAGE_ARGS)

test-package:
	python3 -m unittest discover -s scripts -p 'test_package.py' -v

test: ui
	go test -race ./...

check: ui-check
	go vet ./...
	@test -z "$$(gofmt -l $$(git ls-files '*.go') $$(git ls-files --others --exclude-standard '*.go'))"

fmt:
	gofmt -w $$(git ls-files '*.go') $$(git ls-files --others --exclude-standard '*.go')

clean:
	rm -rf bin
