check: fmt-check vet cyclo test

fmt-check:
    @set -eu; files="$(gofmt -l .)"; if [ -n "$files" ]; then printf '%s\n' "$files"; exit 1; fi

vet:
    go vet ./...

cyclo:
    go tool gocyclo -over 10 .

test:
    #!/bin/sh
    set -eu
    profile=$(mktemp)
    trap 'rm -f "$profile"' EXIT
    go test -race -coverprofile="$profile" ./...
    awk 'NR > 1 { total += $2; if ($3 > 0) covered += $2 }
    END { if (!total) exit 1; printf "Statement coverage: %.2f%% (minimum 85%%)\n", 100 * covered / total; exit(100 * covered < 85 * total) }' "$profile"
