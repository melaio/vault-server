// SPDX-License-Identifier: AGPL-3.0-only

// Package version holds the release this binary was built from.
package version

// Version is set at build time with
// -ldflags "-X github.com/melaio/vault-server/internal/version.Version=1.2.3"
// (Dockerfile, ARG VERSION). A build without it reports "dev".
var Version = "dev"
