package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/ServalHQ/terraform-provider-serval/internal/tfgen"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("tfgen", flag.ContinueOnError)
	flags.SetOutput(stderr)
	catalogPath := flags.String("catalog", "terraform.yaml", "catalog file")
	metadataPath := flags.String("operations", "", "operation metadata emitted by oapi-codegen")
	outputPath := flags.String("output", "internal/generatedtf", "generated output directory")
	packagePath := flags.String("package", "github.com/ServalHQ/terraform-provider-serval/internal/generatedtf", "generated package import path for the registration file; empty omits registration")
	resources := flags.String("resources", "", "comma-separated managed resource targets")
	dataSources := flags.String("data-sources", "", "comma-separated data source targets")
	check := flags.Bool("check", false, "check generated output without writing")
	capabilities := flags.Bool("capabilities", false, "report generation support for every catalog entry")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || *metadataPath == "" {
		fmt.Fprintln(stderr, "tfgen requires -operations and accepts no positional arguments")
		return 2
	}
	if *capabilities && (*check || *resources != "" || *dataSources != "") {
		fmt.Fprintln(stderr, "-capabilities reports the full catalog and cannot be combined with target selection or -check")
		return 2
	}
	compiled, err := catalog.CompileFile(ctx, *catalogPath, catalog.Options{})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	file, err := os.Open(*metadataPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	metadata, err := tfgen.ReadMetadata(file)
	file.Close()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *capabilities {
		result, err := tfgen.Capabilities(ctx, compiled, metadata)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(result); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	files, err := tfgen.Generate(ctx, compiled, metadata, tfgen.Selection{Resources: split(*resources), DataSources: split(*dataSources), PackagePath: *packagePath})
	if err == nil {
		err = tfgen.WriteFiles(*outputPath, files, *check)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if _, err := fmt.Fprintf(stdout, "Verified %d generated Terraform files.\n", len(files)); err != nil {
		return 1
	}
	return 0
}

func split(value string) []string {
	if value == "" {
		return nil
	}
	items := strings.Split(value, ",")
	for index := range items {
		items[index] = strings.TrimSpace(items[index])
	}
	return items
}
