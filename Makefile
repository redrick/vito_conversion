SPEC ?= spec/vito_w447_l2_tourer_4x4.yaml
ADDR ?= 127.0.0.1:8080
OUT  ?= export

.PHONY: help serve export info check calibrate test test-go test-ruby fmt clean

help:
	@echo "make serve       planning viewer on http://$(ADDR)"
	@echo "make export      write .dae / .obj / .stl into $(OUT)/"
	@echo "make info        key dimensions and clearances"
	@echo "make check       validate your modules against the van"
	@echo "make calibrate   what to go and measure"
	@echo "make test        Go + Ruby tests"
	@echo ""
	@echo "Override: make serve ADDR=0.0.0.0:9000  /  make info SPEC=other.yaml"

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
