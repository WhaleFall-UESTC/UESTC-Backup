//go:build !windows

package manager

func systemSessionStore() sessionStore { return nil }
