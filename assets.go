// Package vito carries the van, the built-in layouts and the viewer inside the
// program, so one file is all it takes to run it.
package vito

import "embed"

//go:embed web spec/vito_w447_l2_tourer_4x4.yaml layouts/*.yaml
var Assets embed.FS
