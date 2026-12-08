// Package defaults holds Greenlight's shipped default values that several
// packages share.
package defaults

// IgnoreGlobs are the shipped ignore globs: files that inflate review
// counts without needing a human read. They are seeded into new settings and
// merged back by "restore shipped defaults".
//
// They use the .gitignore-style rules of core.IgnoreMatcher: a name without a
// slash matches at any depth, and a trailing "/" means a directory, so
// "dist/" ignores every dist directory in the repo, nested ones included.
// "dist/**" would instead be anchored at the repo root, because it contains a
// slash.
var IgnoreGlobs = []string{
	// Lockfiles.
	"package-lock.json",
	"npm-shrinkwrap.json",
	"pnpm-lock.yaml",
	"yarn.lock",
	"bun.lock",
	"bun.lockb",
	"deno.lock",
	"go.sum",
	"go.work.sum",
	"Cargo.lock",
	"poetry.lock",
	"uv.lock",
	"Pipfile.lock",
	"pdm.lock",
	"composer.lock",
	"Gemfile.lock",
	"Podfile.lock",
	"pubspec.lock",
	"mix.lock",
	"flake.lock",
	"packages.lock.json",
	"gradle.lockfile",
	// Minified, bundled and mapped output.
	"*.min.js",
	"*.min.css",
	"*.map",
	"dist/",
	"build/",
	"vendor/",
	// Snapshots and generated code.
	"*.snap",
	"__snapshots__/",
	"*.gen.go",
	"*.pb.go",
	"*_pb2.py",
	"*.pb.ts",
	"*.generated.*",
	"*.g.dart",
	"*.freezed.dart",
	"__generated__/",
	"generated/",
	"*.designer.cs",
}
