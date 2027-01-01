package memory

import (
	"github.com/goatherdai/yaah/internal/embedding"
)

// Re-exported embedding vocabulary, moved to internal/embedding (yaah-1100).
// Aliases keep existing memory.* references compiling without migration.
type (
	Embedding     = embedding.Embedding
	Embedder      = embedding.Embedder
	QueryEmbedder = embedding.QueryEmbedder
	HTTPEmbedder  = embedding.HTTPEmbedder
	GGUFEmbedder  = embedding.GGUFEmbedder
)

const DefaultEmbeddingTimeout = embedding.DefaultEmbeddingTimeout

var (
	NewEmbedder      = embedding.NewEmbedder
	NewGGUFEmbedder  = embedding.NewGGUFEmbedder
	EmbedQuery       = embedding.EmbedQuery
	CosineSimilarity = embedding.CosineSimilarity
	EncodeEmbedding  = embedding.EncodeEmbedding
	DecodeEmbedding  = embedding.DecodeEmbedding
)
