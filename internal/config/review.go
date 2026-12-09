package config

// DefaultReviewPassesPerRound is the shipped review-panel topology: three
// aspect reviewers plus two deliberate repeat samples, folded by the
// meta-reviewer. SWR-Bench found n=5 to be the point where aggregation gains
// flatten while cost keeps growing linearly; yaah's own single-fixture
// ablation measured n=5 at ~1.9x the cost of n=3 without a quality
// measurement. It stays the default until that measurement lands.
const DefaultReviewPassesPerRound = 5

// ReviewConfig holds the review-panel topology (`review:` in config.yaml).
type ReviewConfig struct {
	// PassesPerRound is the number of independent reviewer dispatches before
	// the meta-reviewer's fold. 3 is one pass per review specialty
	// (functional, maintainability, interface impact); 5 adds a repeat of the
	// functional and maintainability passes, which is what makes agreement
	// meaningful when a single model's runs disagree. Zero means use the
	// default. Any other value is refused at config validation.
	PassesPerRound int `yaml:"passes_per_round"`
}
