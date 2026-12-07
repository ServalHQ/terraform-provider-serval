package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	providerimpl "github.com/ServalHQ/terraform-provider-serval/internal"
	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/ServalHQ/terraform-provider-serval/internal/tfexamples"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
)

func main() {
	flags := flag.NewFlagSet("examplegen", flag.ExitOnError)
	input := flags.String("catalog", "terraform.yaml", "catalog file")
	output := flags.String("output", "", "temporary output directory")
	flags.Parse(os.Args[1:])
	if *output == "" || flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "examplegen requires -output and accepts no positional arguments")
		os.Exit(2)
	}
	if err := generate(*input, *output); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate(input, output string) error {
	ctx := context.Background()
	compiled, err := catalog.CompileFile(ctx, input, catalog.Options{})
	if err != nil {
		return err
	}
	files, err := tfexamples.Generate(ctx, compiled, providerserver.NewProtocol6(providerimpl.NewProvider("docs")())())
	if err != nil {
		return err
	}
	for name, data := range files {
		if !filepath.IsLocal(name) {
			return fmt.Errorf("invalid generated path %q", name)
		}
		path := filepath.Join(output, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
