module github.com/mind-vm/thinkit/examples/python

go 1.27

replace (
	github.com/mind-vm/thinkit => ../..
	github.com/mind-vm/thinkit/python => ../../python
	github.com/mind-vm/thinkit/python/adapters/thinkit => ../../python/adapters/thinkit
)

require (
	github.com/mind-vm/thinkit v0.1.1
	github.com/mind-vm/thinkit/python v0.1.1
	github.com/mind-vm/thinkit/python/adapters/thinkit v0.1.1
)

require (
	github.com/JohannesKaufmann/dom v0.3.1 // indirect
	github.com/JohannesKaufmann/html-to-markdown/v2 v2.5.2 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/dlclark/regexp2/v2 v2.11.0 // indirect
	github.com/go-sourcemap/sourcemap v2.1.3+incompatible // indirect
	github.com/google/pprof v0.0.0-20260802141513-ef3492d7dac3 // indirect
	github.com/mind-vm/goja v0.0.0-20261225082531-4cd37de490d8 // indirect
	github.com/yuin/goldmark v1.8.5 // indirect
	go.opentelemetry.io/otel v1.45.0 // indirect
	go.opentelemetry.io/otel/trace v1.45.0 // indirect
	golang.org/x/net v0.55.0 // indirect
	golang.org/x/text v0.43.0 // indirect
)
