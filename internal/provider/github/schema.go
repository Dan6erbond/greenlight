package github

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
)

// schema says which optional fields the server's GraphQL schema has. github.com
// and GitHub Enterprise Cloud with data residency have all of them; a GitHub
// Enterprise Server release may lack the newer ones, and asking for a field
// the schema lacks fails the whole query.
type schema struct {
	checks        bool // PullRequest.statusCheckRollup
	checksURL     bool // PullRequest.checksUrl
	rules         bool // Ref.rules (rulesets)
	reviewRequest bool // PullRequest.viewerLatestReviewRequest
	botReviewer   bool // Bot as a RequestedReviewer
	stacks        bool // PullRequest.stackEntry
}

var fullSchema = schema{checks: true, checksURL: true, rules: true, reviewRequest: true, botReviewer: true, stacks: true}

// schemaQuery reads the fields and union members schema depends on.
const schemaQuery = `query {
  pr: __type(name: "PullRequest") { fields { name } }
  ref: __type(name: "Ref") { fields { name } }
  reviewer: __type(name: "RequestedReviewer") { possibleTypes { name } }
}`

type typeName struct {
	Name string `json:"name"`
}

type names []typeName

// schemas holds the probed schema of each GitHub Enterprise Server, by
// GraphQL URL, so every account's client on that server probes it once.
var schemas sync.Map

// schema returns the server's schema: the full one on github.com and
// GitHub Enterprise Cloud with data residency, and on GitHub Enterprise
// Server the one probed once per server. A failed probe is not kept, so
// the next sync asks again.
func (c *Client) schema(ctx context.Context) (schema, error) {
	if isCloud(c.server.Host) {
		s := fullSchema
		s.stacks = c.server.Capabilities.NativeStacks
		return s, nil
	}
	if s, ok := schemas.Load(c.server.GraphQLURL); ok {
		return s.(schema), nil
	}
	res, err := c.query(ctx, schemaQuery, nil)
	if err != nil {
		return schema{}, fmt.Errorf("reading the server's GraphQL schema: %w", err)
	}
	var d struct {
		PR *struct {
			Fields names `json:"fields"`
		} `json:"pr"`
		Ref *struct {
			Fields names `json:"fields"`
		} `json:"ref"`
		Reviewer *struct {
			PossibleTypes names `json:"possibleTypes"`
		} `json:"reviewer"`
	}
	if err := json.Unmarshal(res.Data, &d); err != nil || d.PR == nil || d.Ref == nil || d.Reviewer == nil {
		return schema{}, fmt.Errorf("reading the server's GraphQL schema: GitHub returned no types")
	}
	has := func(ns names, name string) bool {
		return slices.ContainsFunc(ns, func(n typeName) bool { return n.Name == name })
	}
	s := schema{
		checks:        has(d.PR.Fields, "statusCheckRollup"),
		checksURL:     has(d.PR.Fields, "checksUrl"),
		rules:         has(d.Ref.Fields, "rules"),
		reviewRequest: has(d.PR.Fields, "viewerLatestReviewRequest"),
		botReviewer:   has(d.Reviewer.PossibleTypes, "Bot"),
		stacks:        c.server.Capabilities.NativeStacks && has(d.PR.Fields, "stackEntry"),
	}
	schemas.Store(c.server.GraphQLURL, s)
	return s, nil
}
