package internal

import "slices"

func sortedFactories[T any](factories map[string]func() T) []func() T {
	names := make([]string, 0, len(factories))
	for name := range factories {
		names = append(names, name)
	}
	slices.Sort(names)
	result := make([]func() T, 0, len(names))
	for _, name := range names {
		result = append(result, factories[name])
	}
	return result
}
