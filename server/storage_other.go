//go:build !linux && !darwin

package main

import "os"

// 没有目录独占锁的平台只下架版本，禁用物理回收
func lockStorage(_ string) (*os.File, error) { return nil, nil }
