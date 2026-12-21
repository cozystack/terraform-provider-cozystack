//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

// The patterns match the literal's source text, so a %% escape must not start
// a verb: (?:^|[^%])(?:%%)* anchors each %w (or indexed %[n]w) after an even
// run of percent signs.

// cockroachdb/errors renders a format with two %w as %!w(...) and drops both
// causes from errors.Is.
func singleWrapVerb(m dsl.Matcher) {
	m.Import("github.com/cockroachdb/errors")
	m.Match(
		`errors.Errorf($f, $*args)`,
		`errors.Newf($f, $*args)`,
		`errors.NewWithDepthf($_, $f, $*args)`,
	).
		Where(m["f"].Text.Matches(`(?:^|[^%])(?:%%)*%(?:\[\d+\])?w(?:[^%]|%%|%\[\d+\][^w]|%[^%w\[])*%(?:\[\d+\])?w`)).
		Report(`format has more than one %w; use errors.Join for several causes`)
}

// The wrapping functions take the cause as their first argument, and their
// format is a plain message: a %w in it renders as %!w(...) and the argument
// is not a cause for errors.Is.
func noWrapVerbInWrapMessage(m dsl.Matcher) {
	m.Import("github.com/cockroachdb/errors")
	m.Match(
		`errors.Wrapf($_, $f, $*args)`,
		`errors.WithMessagef($_, $f, $*args)`,
		`errors.WrapWithDepthf($_, $_, $f, $*args)`,
	).
		Where(m["f"].Text.Matches(`(?:^|[^%])(?:%%)*%(?:\[\d+\])?w`)).
		Report(`%w is not a wrap verb in $$; the wrapped error is its first argument`)
}
