package main

import "vito/internal/server"

func serve(addr, specPath, webDir string) error {
	return server.Serve(addr, specPath, webDir)
}
