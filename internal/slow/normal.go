// SPDX-License-Identifier: MPL-2.0

//go:build !race

// Package slow is for the time limits of tests.
package slow

// Factor is how much longer things may take. The race detector makes some code
// 20 times slower, while normal runs check the real limits.
const Factor = 1
