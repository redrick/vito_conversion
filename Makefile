SPEC ?= spec/vito_w447_l2_tourer_4x4.yaml
ADDR ?= 127.0.0.1:8080
OUT  ?= export

.PHONY: help app site layouts serve export info check calibrate test test-go test-ruby fmt clean

help:
	@echo "make app         build bin/vito-planner, the whole thing in one file"
	@echo "make site        build the web page into docs/, for GitHub Pages"
	@echo "make layouts     weight, cost and problems of every layout"
	@echo "make serve       planning viewer on http://$(ADDR)"
	@echo "make export      write .dae / .obj / .stl into $(OUT)/"
	@echo "make info        key dimensions and clearances"
	@echo "make check       validate your modules against the van"
	@echo "make calibrate   what to go and measure"
	@echo "make test        Go + Ruby tests"
	@echo ""
	@echo "Override: make serve ADDR=0.0.0.0:9000  /  make info SPEC=other.yaml"

app:
	go build -o bin/vito-planner ./cmd/vito
	@echo "start it with bin/vito-planner - it opens in the browser"

# The whole planner as plain files: the Go part runs in the browser. docs/ is
# what GitHub Pages serves, so run this again before you commit a change.
site:
	rm -rf docs
	cp -r web docs
	cp cmd/vito-web/worker.js "$$(go env GOROOT)/lib/wasm/wasm_exec.js" docs/
	chmod u+w docs/wasm_exec.js
	GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o docs/vito.wasm ./cmd/vito-web
	sed -i.bak 's/<html lang="en">/<html lang="en" data-planner="browser">/' docs/index.html
	rm docs/index.html.bak
	grep -q 'data-planner="browser"' docs/index.html
	touch docs/.nojekyll

layouts:
	go run ./cmd/vito layouts -spec $(SPEC)

serve:
	go run ./cmd/vito serve -spec $(SPEC) -addr $(ADDR)

export:
	go run ./cmd/vito export -spec $(SPEC) -out $(OUT)

info:
	go run ./cmd/vito info -spec $(SPEC)

check:
	go run ./cmd/vito check -spec $(SPEC)

calibrate:
	go run ./cmd/vito calibrate -spec $(SPEC)

test: test-go test-ruby

test-go:
	go test ./...

test-ruby:
	ruby sketchup/vito_builder_test.rb

fmt:
	go fmt ./...

clean:
	rm -rf $(OUT)
