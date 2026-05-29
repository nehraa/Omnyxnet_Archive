.PHONY: all clean capnp go-build py-setup test

all: capnp go-build py-setup

# Cap'n Proto schema generation
capnp:
	@echo "Generating Cap'n Proto bindings..."
	@mkdir -p go/capnproto/schema python/capnproto/schema
	capnp compile -ogo/capnproto/schema schema/network_ml.capnp
	capnp compile -opython python/capnproto/schema/network_ml_capnp.py schema/network_ml.capnp

# Go build
go-build:
	@echo "Building Go components..."
	cd go && go mod tidy
	cd go && go build -o ../bin/omnyxnet ./cmd/main.go

# Python setup
py-setup:
	@echo "Setting up Python environment..."
	python3 -m venv venv
	./venv/bin/pip install -r requirements.txt

# Run tests
test: test-go test-python

test-go:
	@echo "Running Go tests..."
	cd go && go test ./... -v

test-python:
	@echo "Running Python tests..."
	./venv/bin/python -m pytest tests/python -v

# Clean build artifacts
clean:
	rm -rf bin venv
	rm -rf go/capnproto/schema python/capnproto/schema
	find . -type d -name "__pycache__" -exec rm -rf {} +
	find . -type f -name "*.pyc" -delete

# Run the example
run-go:
	./bin/omnyxnet

run-python:
	./venv/bin/python python/main.py
