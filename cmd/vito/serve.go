package main

import (
	"log"
	"os/exec"
	"runtime"
)

// openBrowser shows the planner. If it cannot, the address is in the log.
func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("could not open a browser, go to %s yourself (%v)", url, err)
		return
	}
	go func() { _ = cmd.Wait() }()
}
