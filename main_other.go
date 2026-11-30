//go:build !windows

// A command-line front end for testing the core off Windows. The token comes from
// MOGGER_AUDIT_TOKEN, as in the script's non-Windows mode.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	home, _ := os.UserHomeDir()
	dataDir := flag.String("data", filepath.Join(home, "."+AppID), "data folder")
	configure := flag.String("configure", "", "write a config: the ClavAI address")
	wow := flag.String("wow", "", "with -configure: WoW folders, separated by ;")
	once := flag.Bool("once", false, "check and upload once")
	status := flag.Bool("status", false, "show status")
	uploadFile := flag.String("upload-file", "", "queue an /mms audit export JSON file, then upload")
	retry := flag.Bool("retry-rejected", false, "move rejected records back into the outbox")
	flag.Parse()

	a := NewApp(*dataDir)
	a.Echo = true
	var err error
	switch {
	case *configure != "":
		if p := testAPIURL(*configure); p != "" {
			err = fmt.Errorf("the address %s", p)
			break
		}
		err = a.SaveConfig(&Config{APIURL: *configure, WowFolders: strings.Split(*wow, ";")})
	case *once:
		_, err = a.Pass(true)
	case *status:
		c, _ := a.LoadConfig()
		st, _ := a.LoadState()
		fmt.Print(a.StatusText(c, st))
	case *uploadFile != "":
		_, _, err = a.UploadFile(*uploadFile)
	case *retry:
		_, err = a.RetryRejected()
	default:
		flag.Usage()
	}
	if err != nil {
		a.Log("Error: %v", err)
		os.Exit(1)
	}
}
