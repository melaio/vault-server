// SPDX-License-Identifier: AGPL-3.0-only

//go:build !dev

package web

// devBuild is false in a release build: no X-Api-Id header.
const devBuild = false
