.PHONY: build web test race vet install uninstall clean

build:
	go build -trimpath -o spixr ./cmd/spixr

web:
	./scripts/build-web.sh

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

install:
	@set --; \
	if [ -n "$(PREFIX)" ]; then set -- "$$@" --prefix "$(PREFIX)"; fi; \
	if [ -n "$(BINDIR)" ]; then set -- "$$@" --bindir "$(BINDIR)"; fi; \
	./scripts/install.sh "$$@"

uninstall:
	@set --; \
	if [ -n "$(PREFIX)" ]; then set -- "$$@" --prefix "$(PREFIX)"; fi; \
	if [ -n "$(BINDIR)" ]; then set -- "$$@" --bindir "$(BINDIR)"; fi; \
	./scripts/uninstall.sh "$$@"

clean:
	rm -f spixr
