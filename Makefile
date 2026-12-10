# filthy: on-demand Filecoin chain explorer.
#
# schemas and fixtures need go-state-types (tools/schemagen has its own go.mod);
# the filthy binary itself is stdlib only.

.PHONY: all test schemas fixtures clean

all:
	@mkdir -p bin
	go build -o bin/filthy .

test:
	go vet ./...
	go test -race ./...
	cd tools/schemagen && go vet ./... && go test ./...
	node --test tools/pagetest/

# Regenerate the schema block in index.html from go-state-types.
schemas:
	cd tools/schemagen && go run . -page ../../index.html

# Regenerate the decoder test fixtures from the Go libraries.
fixtures:
	cd tools/schemagen && FILTHY_FIXTURES=$(CURDIR)/tools/pagetest/fixtures.json go test -run TestFixtures -count=1 ./...

clean:
	rm -rf bin
