binary     := "tt"
main       := "./cmd/tt"
project    := "tortuga"
repo       := "github.com/benweidig/tortuga"
module     := repo + "/v3"
desc       := "CLI tool for fetching/pushing/rebasing multiple git repositories at once"
maintainer := "Ben Weidig <ben+tortuga@netzgut.net>"

# version.go is the only place that holds the version.
app_version := `sed -n 's/.*Version = "\(.*\)".*/\1/p' version/version.go`
hash        := `git rev-parse --short HEAD 2>/dev/null || echo n/a`
date        := `date -u +%Y-%m-%dT%H:%M:%SZ`

name        := project + "-" + app_version
build_dir   := "build" / name
release_dir := "release" / name
ldflags     := "-X '" + module + "/version.CommitHash=" + hash + "' -X '" + module + "/version.CompileDate=" + date + "'"

_default:
    @just --list

# Format, check, test and build.
all: clean fmt vet test staticcheck build

# Remove everything the other recipes create.
clean:
    go clean
    rm -rf build/ release/ {{binary}}

# Format the code.
fmt:
    go fmt ./...

# Run go vet.
vet:
    go vet ./...

# Run staticcheck, if it is installed.
staticcheck:
    #!/usr/bin/env bash
    set -euo pipefail
    if command -v staticcheck >/dev/null; then
        staticcheck ./...
    else
        echo "staticcheck not found, skipping (install with: go install honnef.co/go/tools/cmd/staticcheck@latest)"
    fi

# Run the tests. Takes flags for go test, such as -race or -v.
test *flags:
    go test {{flags}} ./...

# Build tt for this machine.
build:
    go build -ldflags "{{ldflags}}" -o {{binary}} {{main}}

# Install tt into the Go bin directory.
install:
    go install -ldflags "{{ldflags}}" {{main}}

# Print the version.
version:
    @echo "{{app_version}}"

# Print the changelog section of this version, without its heading.
notes:
    #!/usr/bin/env bash
    set -euo pipefail
    notes=$(awk -v v="v{{app_version}}" '/^## /{found = ($2 == v); next} found' CHANGELOG.md)
    if [[ -z "${notes//[[:space:]]/}" ]]; then
        echo "CHANGELOG.md has no text for v{{app_version}}" >&2
        exit 1
    fi
    echo "$notes"

# Print the changelog heading of this version. It is the title of the release.
title:
    @awk -v v="v{{app_version}}" '/^## / && $2 == v {sub(/^## /, ""); print; found = 1} END {exit !found}' CHANGELOG.md

# Build all files of a release into release/.
release: clean vet test (_tar "darwin" "amd64") (_tar "darwin" "arm64") (_tar "linux" "amd64") (_tar "linux" "arm64") (_deb "amd64") (_deb "arm64") _formula _pkgbuild
    @echo "Release done! Version: {{app_version}}"

_tar os arch:
    mkdir -p {{build_dir}} {{release_dir}}
    cp README.md CHANGELOG.md LICENSE {{build_dir}}/
    CGO_ENABLED=0 GOOS={{os}} GOARCH={{arch}} go build -ldflags "{{ldflags}} -s -w" -o {{build_dir}}/{{binary}} {{main}}
    tar -czf {{release_dir}}/{{name}}_{{os}}_{{arch}}.tar.gz -C build {{name}}

# Needs dpkg-deb. On macOS: brew install dpkg
_deb arch:
    #!/usr/bin/env bash
    set -euo pipefail
    deb="build/deb-{{arch}}"
    mkdir -p "$deb/DEBIAN" "$deb/usr/bin"
    tar -xzf "{{release_dir}}/{{name}}_linux_{{arch}}.tar.gz" -C "$deb/usr/bin" --strip-components=1 "{{name}}/{{binary}}"
    sed "s/PKG_NAME/{{project}}/g; s/PKG_VERSION/{{app_version}}/g; s/ARCH/{{arch}}/g; s|DESCRIPTION|{{desc}}|g; s|MAINTAINER|{{maintainer}}|g" \
        packaging/deb-control-template > "$deb/DEBIAN/control"
    dpkg-deb --root-owner-group --build "$deb" "{{release_dir}}/{{name}}_linux_{{arch}}.deb"

_formula:
    #!/usr/bin/env bash
    set -euo pipefail
    sum() { sha256sum "{{release_dir}}/{{name}}_$1.tar.gz" | cut -d ' ' -f 1; }
    sed "s|REPO|{{repo}}|g; s/FORMULA_VERSION/{{app_version}}/g; s|DESCRIPTION|{{desc}}|g; s/SHA256_DARWIN_AMD64/$(sum darwin_amd64)/; s/SHA256_DARWIN_ARM64/$(sum darwin_arm64)/" \
        packaging/formula-template.rb > "{{release_dir}}/tortuga.rb"

_pkgbuild:
    #!/usr/bin/env bash
    set -euo pipefail
    sum() { sha256sum "{{release_dir}}/{{name}}_$1.tar.gz" | cut -d ' ' -f 1; }
    sed "s|REPO|{{repo}}|g; s/PKG_NAME/{{project}}-bin/g; s/PKG_VERSION/{{app_version}}/g; s|DESCRIPTION|{{desc}}|g; s|MAINTAINER|{{maintainer}}|g; s/SHA256_AMD64/$(sum linux_amd64)/; s/SHA256_ARM64/$(sum linux_arm64)/" \
        packaging/pkgbuild-template > "{{release_dir}}/PKGBUILD"
