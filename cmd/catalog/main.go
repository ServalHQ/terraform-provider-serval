package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "validate" && args[0] != "inspect") {
		fmt.Fprintln(stderr, "usage: catalog <validate|inspect> [-catalog terraform.yaml] [-spec openapi.yaml]")
		return 2
	}
	command := args[0]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	filename := flags.String("catalog", "terraform.yaml", "catalog file")
	specPath := flags.String("spec", "", "override the catalog's OpenAPI file (relative to working directory)")
	var jsonOutput *bool
	if command == "inspect" {
		jsonOutput = flags.Bool("json", true, "write the resolved catalog as JSON")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "unexpected arguments:", flags.Args())
		return 2
	}
	if jsonOutput != nil && !*jsonOutput {
		fmt.Fprintln(stderr, "inspect supports JSON output only")
		return 2
	}
	compiled, err := catalog.CompileFile(ctx, *filename, catalog.Options{SpecPath: *specPath})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if command == "inspect" {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(compiled); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	} else if _, err := fmt.Fprintln(stdout, "Catalog is valid."); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
