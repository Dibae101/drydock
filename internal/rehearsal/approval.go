package rehearsal

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

// ApprovalBook holds short-lived authorizations in memory. Only a trusted
// operator approval handler may issue tickets; it must obtain the result from
// the runner, never from a browser or from model output. Restart revokes tickets.
type ApprovalBook struct {
	mu      sync.Mutex
	tickets map[string]approval
}

type approval struct {
	fingerprint string
	expires     time.Time
}

const approvalLifetime = 5 * time.Minute
const maxApprovals = 64

var errInvalidApproval = errors.New("approval is absent, stale, already used, or no longer matches")

// IssueAfterConfirmation takes the exact release manifest identifier displayed
// and confirmed by the operator. A batch rehearsal is not by itself sufficient
// for service release eligibility; callers must also enforce their own gates.
func (b *ApprovalBook) IssueAfterConfirmation(req Request, runtime RuntimeEvidence, result BatchResult, manifestID string, now time.Time) (string, error) {
	if !shaFingerprint.MatchString(manifestID) || now.IsZero() {
		return "", errInvalidApproval
	}
	inv, err := PrepareBatch(req, runtime)
	if err != nil {
		return "", err
	}
	if err = ValidateBatchResult(inv, result); err != nil {
		return "", err
	}
	var token [32]byte
	if _, err = rand.Read(token[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(token[:])
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.tickets == nil {
		b.tickets = make(map[string]approval)
	}
	for key, ticket := range b.tickets {
		if !now.Before(ticket.expires) {
			delete(b.tickets, key)
		}
	}
	if len(b.tickets) >= maxApprovals {
		return "", errors.New("too many outstanding release approvals")
	}
	b.tickets[id] = approval{fingerprint: inv.Fingerprint + ":" + manifestID, expires: now.Add(approvalLifetime)}
	return id, nil
}

// Consume atomically retires a ticket, then re-prepares the proposed run using
// current independently verified runtime evidence and the exact manifest digest.
func (b *ApprovalBook) Consume(id string, req Request, runtime RuntimeEvidence, manifestID string, now time.Time) error {
	if !shaFingerprint.MatchString(id) || now.IsZero() {
		return errInvalidApproval
	}
	b.mu.Lock()
	ticket, ok := b.tickets[id]
	delete(b.tickets, id)
	b.mu.Unlock()
	if !ok || !now.Before(ticket.expires) || !shaFingerprint.MatchString(manifestID) {
		return errInvalidApproval
	}
	inv, err := PrepareBatch(req, runtime)
	if err != nil || ticket.fingerprint != inv.Fingerprint+":"+manifestID {
		return errInvalidApproval
	}
	return nil
}
