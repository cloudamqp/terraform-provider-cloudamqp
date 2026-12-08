GOFMT_FILES?=$$(find . -name '*.go')

build: terraform-provider-cloudamqp

tools:
	go install github.com/golangci/golangci-lint/cmd/golangci-lint@v1.64.8

terraform-provider-cloudamqp:
	go build -o terraform-provider-cloudamqp

install:
	go install .

fmt:
	gofmt -s -w $(GOFMT_FILES)

fmtcheck:
	@sh -c "'$(CURDIR)/scripts/gofmtcheck.sh'"

lint:
	golangci-lint run ./...

clean:
	rm -f terraform-provider-cloudamqp 

test:
	TF_ACC=1 go test ./cloudamqp/ -v $(TESTARGS)

.PHONY: clean install fmt fmtcheck lint tools test terraform-provider-cloudamqp
