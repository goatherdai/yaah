package wake

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
)

// CommandDigest binds a durable watch approval to the exact command that was
// approved. The domain separator keeps this digest distinct from other uses of
// SHA-256 in persisted session state.
func CommandDigest(command string) string {
	sum := sha256.Sum256(append([]byte("yaah-wake-command:v1\x00"), []byte(command)...))
	return hex.EncodeToString(sum[:])
}

type watchCommandApprovalKey struct{}

// WithWatchCommandApproval attaches the approval minted when a watch was
// armed. Manager.startWatch installs it on the poller context, which is not
// descended from the arming tool call and therefore cannot carry that call's
// grant.
func WithWatchCommandApproval(ctx context.Context, digest string) context.Context {
	if digest == "" {
		return ctx
	}
	return context.WithValue(ctx, watchCommandApprovalKey{}, digest)
}

// WatchCommandApproval returns the command-bound approval on a poller context.
func WatchCommandApproval(ctx context.Context) string {
	digest, _ := ctx.Value(watchCommandApprovalKey{}).(string)
	return digest
}
