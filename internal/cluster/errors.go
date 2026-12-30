package cluster

import "errors"

var (
	ErrCommitUnavailable = errors.New("commit unavailable")
	ErrLeaderUnavailable = errors.New("leader unavailable")
)

type PublishResult struct {
	Published  bool
	FirstIndex uint64
	LastIndex  uint64
	Object     string
}
