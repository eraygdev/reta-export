package retaexport

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractFileSymbolsMultiLanguage(t *testing.T) {
	proj := t.TempDir()
	writeTestFile(t, filepath.Join(proj, "go.mod"), "module example.com/app\n\ngo 1.26.0\n")
	writeTestFile(t, filepath.Join(proj, "package.json"), `{"name": "@app/web"}`+"\n")
	writeTestFile(t, filepath.Join(proj, "internal", "core.go"), strings.Join([]string{
		"package internal",
		`import ("fmt"; "example.com/app/util")`,
		"type Config struct { Host string; Port int }",
		"type Runner interface { Run() error }",
		"func Start(cfg Config) error { return fmt.Errorf(\"%v\", cfg) }",
	}, "\n")+"\n")
	writeTestFile(t, filepath.Join(proj, "web", "app.ts"), strings.Join([]string{
		`import React from "react";`,
		`import { api } from "./api";`,
		`export interface User { id: string; }`,
		`export async function fetchUser(id: string): Promise<User> { return api(id); }`,
	}, "\n")+"\n")
	writeTestFile(t, filepath.Join(proj, "scripts", "worker.py"), strings.Join([]string{
		"import os",
		"from web import helper",
		"class JobRunner(Base):",
		"    async def run(self, job_id: str) -> bool:",
		"        return True",
	}, "\n")+"\n")
	writeTestFile(t, filepath.Join(proj, "native", "lib.rs"), strings.Join([]string{
		"use std::io;",
		"use crate::engine::State;",
		"pub struct Engine { ready: bool }",
		"pub fn boot(state: State) -> bool { true }",
	}, "\n")+"\n")
	writeTestFile(t, filepath.Join(proj, "bin", "deploy.sh"), strings.Join([]string{
		"#!/usr/bin/env bash",
		"source ./env.sh",
		"deploy_app() {",
		"  echo ok",
		"}",
	}, "\n")+"\n")

	cases := []struct {
		rel          string
		wantRole     string
		wantInternal string
		wantExternal string
		wantSymbol   string
	}{
		{"internal/core.go", roleCore, "example.com/app/util", "fmt", "func Start(cfg Config) error"},
		{"web/app.ts", roleCore, "./api", "react", "export async function fetchUser(id: string): Promise<User>"},
		{"scripts/worker.py", roleCore, "web", "os", "async def JobRunner.run(self, job_id: str) -> bool"},
		{"native/lib.rs", roleCore, "crate::engine::State", "std::io", "pub fn boot(state: State) -> bool"},
		{"bin/deploy.sh", roleCore, "./env.sh", "", "deploy_app()"},
	}

	for _, tc := range cases {
		t.Run(tc.rel, func(t *testing.T) {
			raw := []byte(readTestFile(t, filepath.Join(proj, filepath.FromSlash(tc.rel))))
			fs := ExtractFileSymbols(proj, tc.rel, raw)
			if fs.Role != tc.wantRole {
				t.Fatalf("Role = %q, want %q", fs.Role, tc.wantRole)
			}
			if tc.wantInternal != "" && !strings.Contains(strings.Join(fs.InternalDeps, ","), tc.wantInternal) {
				t.Fatalf("InternalDeps = %v, want %q", fs.InternalDeps, tc.wantInternal)
			}
			if tc.wantExternal != "" && !strings.Contains(strings.Join(fs.ExternalDeps, ","), tc.wantExternal) {
				t.Fatalf("ExternalDeps = %v, want %q", fs.ExternalDeps, tc.wantExternal)
			}
			var sigs []string
			for _, s := range fs.Symbols {
				sigs = append(sigs, s.Signature)
			}
			assertContains(t, strings.Join(sigs, "\n"), tc.wantSymbol)
		})
	}
}

func TestRepoMapAndTieredFormats(t *testing.T) {
	proj := t.TempDir()
	writeTestFile(t, filepath.Join(proj, "go.mod"), "module example.com/demo\n\ngo 1.26.0\n")
	writeTestFile(t, filepath.Join(proj, "cmd", "app", "main.go"), "package main\nfunc main() {}\n")
	writeTestFile(t, filepath.Join(proj, "util", "math.go"), "package util\nfunc Add(a, b int) int { return a + b }\n")

	deps, _ := testDeps(t)
	outPath := filepath.Join(proj, "exports", "project_export.md")

	assertExitCode(t, RunWithDeps([]string{"-r", proj, "--format", "repomap"}, deps), 0)
	mapOut := readTestFile(t, outPath)
	assertContains(t, mapOut, "## Repo Map")
	assertContains(t, mapOut, "`cmd/app/main.go` [entrypoint]")
	assertContains(t, mapOut, "`func Add(a, b int) int`")
	assertNotContains(t, mapOut, "return a + b")

	assertExitCode(t, RunWithDeps([]string{"-r", proj, "--format", "tiered"}, deps), 0)
	tieredOut := readTestFile(t, outPath)
	assertContains(t, tieredOut, "## Repo Map")
	assertContains(t, tieredOut, "## Contents")
	assertContains(t, tieredOut, "return a + b")
}
