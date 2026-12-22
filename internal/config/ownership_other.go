//go:build !unix

package config

func adoptOwner(target, path string) {}
