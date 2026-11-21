GO              ?= go
LINTER          ?= golangci-lint
ALIGNER         ?= betteralign
RUMDL           ?= rumdl
VULNCHECK       ?= govulncheck
VULNCHECK_SOFT  ?= 0
BENCHSTAT       ?= benchstat
BENCH_COUNT     ?= 6
BENCH_REF       ?= bench_baseline.txt
FUZZ_TIME       ?= 20s
ASMGEN_GO       = GOWORK=off $(GO) -C $(ASMGEN_REF)
ASMGEN_REF      ?= ./internal/simd/asmgen

BCDEC_REV    := 93628fe5627102fe5187b7eeb99122dec6612c36
BCDEC_URL    := https://raw.githubusercontent.com/iOrange/bcdec/$(BCDEC_REV)/bcdec.h
BCDEC_SHA256 := f54dcae4a2f5dc3008f66814fb57653134a568cdce461c1b4bb3dfc7d6061204
BCDEC_HEADER := testdata/gen/bcdec.h

BENCH_REF_MULTI  ?= bench_baseline_multi.txt
BENCH_REF_SINGLE ?= bench_baseline_single.txt

.NOTPARALLEL:

.PHONY: check-fast check ci

check-fast: markdown-lint generate verify tidy vet align-fix lint-fix test test-pure
check: check-fast test-386 test-386-pure test-race test-race-pure vulncheck fuzz
ci: download tools-ci generate-check verify tidy-check vulncheck vet align lint test test-pure test-386 test-386-pure

.PHONY: generate generate-check

generate:
	GOWORK=off $(GO) -C $(ASMGEN_REF) run . \
		-out ../kernels_amd64.s -stubs ../kernels_stubs_amd64.go -pkg simd
	gofmt -w internal/simd/kernels_stubs_amd64.go

generate-check: generate
	git diff --exit-code -- internal/simd

.PHONY: gen-parity-fixtures gen-parity-fixtures-clean gen-parity-fixtures-check

gen-parity-fixtures:
	mkdir -p testdata/parity
	curl -sSfLo $(BCDEC_HEADER) $(BCDEC_URL)
	echo "$(BCDEC_SHA256)  $(BCDEC_HEADER)" | sha256sum --check --status -
	$(CC) -std=c99 -O2 -Wall -Wextra -Werror -o testdata/gen/gen_parity testdata/gen/gen_parity.c
	./testdata/gen/gen_parity

gen-parity-fixtures-clean:
	rm -f $(BCDEC_HEADER) testdata/gen/gen_parity testdata/gen/gen_parity.exe

gen-parity-fixtures-check: gen-parity-fixtures
	git diff --exit-code -- testdata/parity

.PHONY: test test-386 test-race test-pure test-386-pure test-race-pure

test:
	$(GO) test ./...

test-386:
	GOARCH=386 $(GO) test -count=1 ./...

test-race:
	$(GO) test -race ./...

test-pure:
	$(GO) test -tags purego ./...

test-386-pure:
	GOARCH=386 $(GO) test -tags purego ./...

test-race-pure:
	$(GO) test -tags purego -race ./...

.PHONY: bench bench-multi bench-single \
	bench-fast bench-multi-fast bench-single-fast \
	bench-reset bench-multi-reset bench-single-reset

bench: bench-multi bench-single

bench-multi:
	@tmp=$$(mktemp); \
	BCN_BENCH_LARGE=1 $(GO) test ./... -run=^$$ -bench 'Benchmark' -benchmem -count=$(BENCH_COUNT) | tee "$$tmp"; \
	if [ -f "$(BENCH_REF_MULTI)" ]; then \
		$(BENCHSTAT) "$(BENCH_REF_MULTI)" "$$tmp"; \
	else \
		cp "$$tmp" "$(BENCH_REF_MULTI)" && echo "Baseline multi-thread saved to $(BENCH_REF_MULTI)"; \
	fi; \
	rm -f "$$tmp"

bench-single:
	@tmp=$$(mktemp); \
	GOMAXPROCS=1 $(GO) test ./... -run=^$$ -bench 'Benchmark' -benchmem -count=$(BENCH_COUNT) | tee "$$tmp"; \
	if [ -f "$(BENCH_REF_SINGLE)" ]; then \
		$(BENCHSTAT) "$(BENCH_REF_SINGLE)" "$$tmp"; \
	else \
		cp "$$tmp" "$(BENCH_REF_SINGLE)" && echo "Baseline single-thread saved to $(BENCH_REF_SINGLE)"; \
	fi; \
	rm -f "$$tmp"

bench-fast: bench-multi-fast bench-single-fast

bench-multi-fast:
	BCN_BENCH_LARGE=1 $(GO) test ./... -run=^$$ -bench 'Benchmark' -benchmem

bench-single-fast:
	GOMAXPROCS=1 $(GO) test ./... -run=^$$ -bench 'Benchmark' -benchmem

bench-reset: bench-multi-reset bench-single-reset

bench-multi-reset:
	rm -f "$(BENCH_REF_MULTI)"

bench-single-reset:
	rm -f "$(BENCH_REF_SINGLE)"

.PHONY: fuzz

fuzz:
	$(GO) test -run='^$$' -fuzz='^FuzzScoreBC1Palette$$' -fuzztime=$(FUZZ_TIME) .
	$(GO) test -run='^$$' -fuzz='^FuzzPackBC1Indices$$' -fuzztime=$(FUZZ_TIME) .
	$(GO) test -run='^$$' -fuzz='^FuzzAlphaKernels$$' -fuzztime=$(FUZZ_TIME) .
	$(GO) test -run='^$$' -fuzz='^FuzzDecodeNoPanic$$' -fuzztime=$(FUZZ_TIME) .
	$(GO) test -run='^$$' -fuzz='^FuzzDecodeBC6HNoPanic$$' -fuzztime=$(FUZZ_TIME) .

.PHONY: download verify vet tidy tidy-check fmt fmt-check vulncheck lint lint-fix lint-names align align-fix

download:
	$(GO) mod download
	$(ASMGEN_GO) mod download

verify:
	$(GO) mod verify
	$(ASMGEN_GO) mod verify

vet:
	$(GO) vet ./...
	$(ASMGEN_GO) vet ./...

tidy:
	$(GO) mod tidy
	$(ASMGEN_GO) mod tidy

tidy-check:
	@$(GO) mod tidy
	@$(ASMGEN_GO) mod tidy
	@test -z "$$(git status --porcelain -- go.mod go.sum $(ASMGEN_REF)/go.mod $(ASMGEN_REF)/go.sum)" || { \
		echo "go mod tidy: repository is not tidy"; \
		exit 1; \
	}

fmt:
	$(LINTER) fmt ./...
	cd $(ASMGEN_REF) && GOWORK=off $(LINTER) fmt ./...

fmt-check:
	$(LINTER) fmt --diff ./...
	cd $(ASMGEN_REF) && GOWORK=off $(LINTER) fmt --diff ./...

vulncheck:
	$(VULNCHECK) ./... $(if $(filter 1,$(VULNCHECK_SOFT)),|| test $$? -eq 3)
	cd $(ASMGEN_REF) && GOWORK=off $(VULNCHECK) ./... $(if $(filter 1,$(VULNCHECK_SOFT)),|| test $$? -eq 3)

lint: lint-names
	$(LINTER) run ./...
	cd $(ASMGEN_REF) && GOWORK=off $(LINTER) run ./...

lint-fix: fmt lint-names
	$(LINTER) run --fix --disable=goheader ./...
	cd $(ASMGEN_REF) && GOWORK=off $(LINTER) run --fix --disable=goheader ./...
	@git grep --untracked --exclude-standard -nE '^//.*(\^20\[|\^\()' -- '*.go'; test $$? -eq 1
	$(LINTER) run --enable-only=goheader ./...
	cd $(ASMGEN_REF) && GOWORK=off $(LINTER) run --enable-only=goheader ./...

lint-names:
	@if out=$$(git grep -nP '^(?!.*//\s*nolint:fname\b)\s*func\s+\w{65,}\(' -- '*.go'); then \
		printf '%s\n' 'Function names exceed 64 characters. Shorten them:' "$$out"; \
		exit 1; \
	else test $$? -eq 1; fi

align:
	$(ALIGNER) ./...
	cd $(ASMGEN_REF) && GOWORK=off $(ALIGNER) ./...

align-fix:
	$(ALIGNER) -apply ./... || { test $$? -eq 3 && $(ALIGNER) ./...; }
	cd $(ASMGEN_REF) && { GOWORK=off $(ALIGNER) -apply ./... || { test $$? -eq 3 && GOWORK=off $(ALIGNER) ./...; }; }

.PHONY: tools tools-ci tool-golangci-lint tool-betteralign tool-benchstat

tools: tool-golangci-lint tool-betteralign tool-govulncheck tool-benchstat
tools-ci: tool-golangci-lint tool-govulncheck tool-betteralign

tool-golangci-lint:
	$(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest

tool-betteralign:
	$(GO) install github.com/dkorunic/betteralign/cmd/betteralign@latest

tool-govulncheck:
	$(GO) install golang.org/x/vuln/cmd/govulncheck@latest

tool-benchstat:
	$(GO) install golang.org/x/perf/cmd/benchstat@latest

.PHONY: markdown-lint markdown-fix

define run-rumdl
	@if command -v $(RUMDL) &>/dev/null; then \
		$(RUMDL) $(1); \
	else \
		echo "WARN: $(RUMDL) not found; skipping markdown lint."; \
		echo 'WARN: Install it https://github.com/rvben/rumdl'; \
	fi
endef

markdown-lint:
	$(call run-rumdl,check)

markdown-fix:
	$(call run-rumdl,check --fix)

.PHONY: release-notes

release-notes:
	@awk '\
	/^<!--/,/^-->/ { next } \
	/^## \[[0-9]+\.[0-9]+\.[0-9]+\]/ { if (found) exit; found=1; next } \
	found { \
		if (/^## \[/) { exit } \
		if (/^$$/) { flush(); print; next } \
		if (/^\* / || /^- /) { flush(); buf=$$0; next } \
		if (/^###/ || /^\[/) { flush(); print; next } \
		sub(/^[ \t]+/, ""); sub(/[ \t]+$$/, ""); \
		if (buf != "") { buf = buf " " $$0 } else { buf = $$0 } \
		next \
	} \
	function flush() { if (buf != "") { print buf; buf = "" } } \
	END { flush() } \
	' CHANGELOG.md
