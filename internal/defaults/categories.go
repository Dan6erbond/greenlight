package defaults

// Category is a shipped file category, seeded into the app settings on the
// first run like the ignore globs, and added back by "Restore shipped
// defaults" when it is missing.
type Category struct {
	Name            string
	Color           string
	Globs           []string
	CountInEstimate bool
}

// Categories are the shipped file categories. Tests are left out of the
// estimate, because the estimate should reflect what you actually read.
var Categories = []Category{
	{
		Name:  "Tests",
		Color: "yellow",
		Globs: []string{
			"spec/**",
			"**/*.spec.ts",
			"**/*.test.*",
			"**/*_test.go",
			"**/__tests__/**",
			"**/test/**",
			"**/tests/**",
		},
		CountInEstimate: false,
	},
}
