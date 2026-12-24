# Contributing

For a bug, include Go version, Redis version, a minimal sanitized flow, expected behavior and actual output. Keep credentials and customer text out of reports. For a security issue use private vulnerability reporting if available, or contact the maintainer privately.

Run gofmt on changed Go files, go vet ./... and go test -race ./... before submitting a pull request. For queue changes run the integration test against disposable Redis. Include a regression test and update the example configuration if the API changes. Use httptest fixtures for provider tests. Contributions are accepted under the MIT license.
