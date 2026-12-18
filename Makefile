.PHONY: build test fuzz cover lint vuln fmt tidy check demo icon emoji

build:
	go build -trimpath -o slk .

test:
	go test -race ./...

fuzz:
	go test -run='^$$' -fuzz=FuzzNewer -fuzztime=30s ./internal/update

cover:
	go test -coverpkg=./... -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out

lint:
	golangci-lint run ./...

vuln:
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

fmt:
	golangci-lint fmt ./...

tidy:
	go mod tidy

# Everything CI runs.
check: tidy lint test vuln

# Try it on the simulated workspace.
demo:
	go run . --demo

# Redraw the app icon (assets/icon.*, internal/notify/icon.png).
icon:
	go run ./internal/tools/icon

# Refresh Slack's emoji names (internal/slack/emoji.tsv).
emoji:
	go run ./internal/tools/emoji
