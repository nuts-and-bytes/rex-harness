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
	install -m 0755 scripts/rex-super $(PREFIX)/rex-super
	install -m 0755 scripts/rex-project $(PREFIX)/rex-project
	install -m 0755 scripts/rex-control-tab $(PREFIX)/rex-control-tab
	install -m 0755 scripts/rex-cheatsheet $(PREFIX)/rex-cheatsheet
	@echo "Installed rex-harness, rex-hub, rex-super, rex-project, rex-control-tab, rex-cheatsheet to $(PREFIX)"

clean:
	rm -f $(BINARY) rex-hub-candidate
