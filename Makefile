PREFIX ?= $(HOME)/.local/bin
BINARY := rex-harness

.PHONY: all build test install clean

all: test build

build:
	go build -o $(BINARY) .

test:
	go test -count=1 ./...

install: build
	mkdir -p $(PREFIX)
	install -m 0755 $(BINARY) $(PREFIX)/rex-harness
	ln -sf $(PREFIX)/rex-harness $(PREFIX)/rex-hub
	@if [ ! -f $(PREFIX)/rex-super ]; then \
		install -m 0755 scripts/rex-super $(PREFIX)/rex-super; \
	fi
	@echo "Installed rex-harness (and rex-hub alias) to $(PREFIX)"

clean:
	rm -f $(BINARY) rex-hub-candidate
