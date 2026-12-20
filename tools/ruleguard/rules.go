//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

// cockroachdb/errors renders a format with two %w as %!w(...) and drops both
// causes from errors.Is.
func singleWrapVerb(m dsl.Matcher) {
	m.Import("github.com/cockroachdb/errors")
	m.Match(`errors.Errorf($f, $*args)`, `errors.Newf($f, $*args)`).
		Where(m["f"].Text.Matches(`%w.*%w`)).
		Report(`format has more than one %w; use errors.Join for several causes`)
}
