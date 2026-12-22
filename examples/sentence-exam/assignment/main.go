// Command assignment generates or checks an offline Sprint 945 design.
// It cannot resolve models or dispatch trials.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/qiangli/bashy/examples/sentence-exam/internal/design"
)

// Requiring the canonical encoding also rejects unknown or duplicate keys.
func run(dir, book string, seed uint64, verify string) error {
	m, err := design.Generate(dir, book, seed)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if verify != "" {
		saved, err := os.ReadFile(verify)
		if err != nil {
			return err
		}
		if !bytes.Equal(saved, data) {
			return fmt.Errorf("manifest mismatch: check seed, mode, inputs, roster and block order")
		}
		fmt.Printf("Template verified: %d blocks, pilot %s, reference %s\n", len(m.Blocks), m.PilotSHA256, m.ReferenceSHA256)
		return nil
	}
	_, err = os.Stdout.Write(data)
	return err
}

func main() {
	dir := flag.String("data", "..", "sentence-exam directory")
	book := flag.String("book", "open", "open, link or none")
	seed := flag.Uint64("seed", 945, "assignment seed")
	verify := flag.String("verify", "", "verify exact manifest bytes instead of emitting JSON")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*dir, *book, *seed, *verify); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
