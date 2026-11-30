// moggersign makes the update signing key and signs releases.
//
//	moggersign keygen                      make a key pair (once)
//	moggersign sign -version 2.1.0 -url URL [-notes text] [-out latest.json] MoggerAudit.exe
//	moggersign verify -pub KEY latest.json MoggerAudit.exe
//
// sign reads the private key from MOGGER_SIGNING_KEY, or from the file given with -key.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"

	"moggeraudit/updsig"
)

func main() {
	if len(os.Args) < 2 && runtime.GOOS == "windows" {
		// Double-clicked: make the key pair in this folder, and keep the window open to read.
		if err := keygen(nil); err != nil {
			fmt.Println("moggersign:", err)
		}
		fmt.Print("\nPress Enter to close.")
		bufio.NewReader(os.Stdin).ReadString('\n')
		return
	}
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "keygen":
		err = keygen(os.Args[2:])
	case "sign":
		err = sign(os.Args[2:])
	case "verify":
		err = verify(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "moggersign:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: moggersign keygen | sign -version V -url URL [-notes T] [-out FILE] EXE | verify -pub KEY JSON EXE")
	os.Exit(2)
}

func keygen(args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ExitOnError)
	out := fs.String("out", "mogger-update-private-key.txt", "where to save the private key")
	fs.Parse(args)
	if _, err := os.Stat(*out); err == nil {
		return fmt.Errorf("%s already exists; move it away first so a key is never overwritten", *out)
	}
	pub, priv, err := updsig.GenerateKey()
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, []byte(priv+"\n"), 0o600); err != nil {
		return err
	}
	_ = os.WriteFile("mogger-update-public-key.txt", []byte(pub+"\n"), 0o644)
	fmt.Printf(`Made a new update signing key.

PUBLIC KEY (safe to share, also saved to mogger-update-public-key.txt). In GitHub: Settings > Secrets and variables > Actions >
Variables > New repository variable, name MOGGER_UPDATE_PUBLIC_KEY, value:

  %s

PRIVATE KEY saved to %s. In GitHub: Settings > Secrets and variables > Actions >
Secrets > New repository secret, name MOGGER_SIGNING_KEY, value: the line in that file.

Then keep a copy of that file somewhere safe (a password manager) and delete it here.
Anyone with it can push code to every officer's PC. If you lose it, installed copies
can't update themselves any more and need a manual reinstall.
`, pub, *out)
	return nil
}

func privateKey(path string) (string, error) {
	if path != "" {
		b, err := os.ReadFile(path)
		return string(b), err
	}
	if k := os.Getenv("MOGGER_SIGNING_KEY"); k != "" {
		return k, nil
	}
	return "", errors.New("no private key: set MOGGER_SIGNING_KEY or pass -key FILE")
}

func sign(args []string) error {
	fs := flag.NewFlagSet("sign", flag.ExitOnError)
	version := fs.String("version", "", "the release version, such as 2.1.0")
	url := fs.String("url", "", "where the exe will be downloaded from")
	notes := fs.String("notes", "", "a one-line summary shown to officers")
	keyFile := fs.String("key", "", "private key file (default: MOGGER_SIGNING_KEY)")
	out := fs.String("out", "latest.json", "where to write the release file")
	fs.Parse(args)
	if fs.NArg() != 1 || *version == "" || *url == "" {
		usage()
	}
	if _, err := updsig.ParseVersion(*version); err != nil {
		return err
	}
	if !strings.HasPrefix(*url, "https://") {
		return errors.New("the download address must start with https://")
	}
	k, err := privateKey(*keyFile)
	if err != nil {
		return err
	}
	priv, err := updsig.ParsePrivateKey(k)
	if err != nil {
		return err
	}
	sum, size, err := updsig.FileSHA256(fs.Arg(0))
	if err != nil {
		return err
	}
	v := strings.TrimPrefix(*version, "v")
	r := updsig.Release{Version: v, URL: *url, SHA256: sum, Size: size, Signature: updsig.Sign(priv, v, sum), Notes: *notes}
	data, _ := json.MarshalIndent(r, "", "  ")
	if err := os.WriteFile(*out, append(data, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("Signed %s %s (%d bytes, sha256 %s) into %s\n", fs.Arg(0), v, size, sum, *out)
	return nil
}

func verify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	pub := fs.String("pub", os.Getenv("MOGGER_UPDATE_PUBLIC_KEY"), "the public key")
	fs.Parse(args)
	if fs.NArg() != 2 {
		usage()
	}
	data, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	var r updsig.Release
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}
	if err := updsig.Verify(*pub, r); err != nil {
		return err
	}
	sum, size, err := updsig.FileSHA256(fs.Arg(1))
	if err != nil {
		return err
	}
	if !strings.EqualFold(sum, r.SHA256) || size != r.Size {
		return errors.New("the exe does not match latest.json")
	}
	fmt.Printf("OK: %s is the signed %s\n", fs.Arg(1), r.Version)
	return nil
}
