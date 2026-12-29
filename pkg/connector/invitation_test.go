package connector

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cloudflare/cloudflare-go"
	v2 "github.com/conductorone/baton-sdk/pb/c1/connector/v2"
	rs "github.com/conductorone/baton-sdk/pkg/types/resource"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
)

const testAccountID = "account-1"

// newTestClient returns a Cloudflare client that talks to a local server running handler.
func newTestClient(t *testing.T, handler http.HandlerFunc) *cloudflare.API {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	client, err := cloudflare.NewWithAPIToken("test-token", cloudflare.BaseURL(server.URL))
	require.NoError(t, err)
	return client
}

func pendingMemberJSON(id, email string) string {
	return fmt.Sprintf(`{"id":%q,"status":"pending","user":{"id":"","email":%q},"roles":[]}`, id, email)
}

func assertPendingInvitation(t *testing.T, resource *v2.Resource, membershipID string) {
	t.Helper()

	assert.Equal(t, resourceTypeInvitation.Id, resource.GetId().GetResourceType())
	assert.Equal(t, membershipID, resource.GetId().GetResource())
	assert.Equal(t, v2.Status_RESOURCE_STATUS_PENDING, resource.GetStatus().GetStatus())
	assert.Equal(t, "Pending", resource.GetStatus().GetDetails())
}

// An enabled account would let the access request resume before the invitation is accepted.
func TestInvitationListReturnsPendingStatus(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/accounts/"+testAccountID+"/members", r.URL.Path)
		assert.Equal(t, "pending", r.URL.Query().Get("status"))

		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"success":true,"result":[%s,%s],"result_info":{"page":1}}`,
			pendingMemberJSON("member-1", "one@example.com"),
			pendingMemberJSON("member-2", "two@example.com"),
		)
	})

	resources, _, err := invitationBuilder(client, testAccountID, "").List(t.Context(), nil, rs.SyncOpAttrs{})
	require.NoError(t, err)
	require.Len(t, resources, 2)

	assertPendingInvitation(t, resources[0], "member-1")
	assertPendingInvitation(t, resources[1], "member-2")
}

func TestCreateAccountReturnsPendingInvitation(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/accounts/"+testAccountID+"/members", r.URL.Path)

		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"success":true,"result":%s}`, pendingMemberJSON("member-1", "someone@example.com"))
	})

	profile, err := structpb.NewStruct(map[string]interface{}{"roles": []interface{}{"role-1"}})
	require.NoError(t, err)

	response, _, _, err := userBuilder(client, testAccountID).CreateAccount(t.Context(), &v2.AccountInfo{
		Emails:  []*v2.AccountInfo_Email{{Address: "someone@example.com", IsPrimary: true}},
		Profile: profile,
	}, nil)
	require.NoError(t, err)

	result, ok := response.(*v2.CreateAccountResponse_ActionRequiredResult)
	require.True(t, ok, "expected an action required result, got %T", response)
	assertPendingInvitation(t, result.GetResource(), "member-1")
}
