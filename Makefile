# Floor Play — build, test and ship to the Pi.
#
#   make dev                 desktop simulator: http://localhost:8080 (+ /sim)
#   make cam                 desktop with your real webcam
#   make test                unit + end-to-end simulator tests
#   make pi                  cross-compile for Pi Zero W (ARMv6) -> dist/
#   make bundle              prepare standalone installer for copying to the Pi
#   make install PI=host     first-time setup over SSH (installs service etc.)
#   make deploy  PI=host     push a new build over the web API (no SSH needed)
#   make probe   PI=host     print camera/display/power info from the Pi
#   make logs    PI=host     follow the service log
#
# PI is the Pi's hostname or IP (default floorplay.local). SSH_USER is the
# user you created in Raspberry Pi Imager. Deploy prompts for the control password.

PI       ?= floorplay.local
SSH_USER ?= pi
SSH      := $(SSH_USER)@$(PI)
ifndef VERSION
VERSION  := $(shell git describe --always --dirty 2>/dev/null || date +%Y%m%d-%H%M%S)
endif
LDFLAGS  := -s -w -X main.version=$(VERSION)
BIN      := dist/floorplay-armv6
ADDR     ?= 127.0.0.1:8080
SHELL    := /bin/bash

.PHONY: dev cam test bench pi bundle install deploy probe logs ssh clean

dev:
	cd app && go run -ldflags "-X main.version=dev" ./cmd/floorplay -sim -data ../.devdata -addr $(ADDR)

cam:
	cd app && go run -ldflags "-X main.version=dev" ./cmd/floorplay -camera auto -display none -data ../.devdata-cam -addr $(ADDR)

test:
	@for f in deploy/*.sh; do bash -n "$$f" || exit 1; done
	cd app && go vet ./... && GOARCH=arm GOARM=6 go vet ./... && go test ./...

bench:
	cd app && go test -run xxx -bench . -benchtime 200x ./internal/engine/ ./internal/display/

pi:
	@mkdir -p dist
	cd app && GOOS=linux GOARCH=arm GOARM=6 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o ../$(BIN) ./cmd/floorplay
	@ls -lh $(BIN) && echo "version $(VERSION)"

bundle: pi
	tar czf dist/floorplay-install.tar.gz -C dist floorplay-armv6 -C ../deploy install.sh floorplay.service floorplay-hotspot.sh floorplay-hotspot.service probe.sh

install: bundle
	@set -e; dir=$$(ssh $(SSH) 'mktemp -d /tmp/floorplay.XXXXXXXX'); \
	  [[ "$$dir" =~ ^/tmp/floorplay\.[a-zA-Z0-9]{8}$$ ]]; \
	  ssh $(SSH) "tar xzf - -C $$dir" < dist/floorplay-install.tar.gz; \
	  ssh -t $(SSH) "cd $$dir && sudo bash install.sh && cd / && rm -rf $$dir"

deploy: pi
	@echo "Uploading $(VERSION) to http://$(PI)/ ..."
	@set -e; if [[ -z "$$PASSWORD" ]]; then read -rs -p "Control password: " PASSWORD; echo; fi; \
	  curl --fail-with-body -sS -u "floorplay:$$PASSWORD" -F binary=@$(BIN) http://$(PI)/api/system/update; \
	  echo "Waiting for restart..."; for i in $$(seq 1 30); do sleep 2; \
	  v=$$(curl -fsS --max-time 3 -u "floorplay:$$PASSWORD" http://$(PI)/api/state 2>/dev/null | sed -n 's/.*"version":"\([^"]*\)".*/\1/p'); \
	  if [ "$$v" = "$(VERSION)" ]; then echo "Running $$v"; exit 0; fi; done; \
	  echo "Device did not come back with $(VERSION); check 'make logs'"; exit 1

probe:
	ssh $(SSH) 'bash -s' < deploy/probe.sh

logs:
	ssh -t $(SSH) 'journalctl -u floorplay -f -n 100'

ssh:
	ssh $(SSH)

clean:
	rm -f $(BIN) dist/floorplay-install.tar.gz
