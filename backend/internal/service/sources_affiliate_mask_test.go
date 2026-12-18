//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type maskedInviteeRepo struct{ AffiliateRepository }

func (maskedInviteeRepo) ListInvitees(context.Context, int64, int) ([]AffiliateInvitee, error) {
	return []AffiliateInvitee{
		{Email: "aPRIVATE@bPRIVATE.invalid", Username: " 名PRIVATE "},
		{Email: "invalid", Username: " "},
	}, nil
}

func TestAffiliateListMasksBothInviteeFields(t *testing.T) {
	svc := &AffiliateService{repo: maskedInviteeRepo{}}
	invitees, err := svc.listInvitees(context.Background(), 1)
	require.NoError(t, err)
	require.Equal(t, []AffiliateInvitee{
		{Email: "a***@b***.invalid", Username: "名***"},
		{Email: "***"},
	}, invitees)
}
