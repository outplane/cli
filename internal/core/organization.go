package core

import (
	"context"

	"github.com/outplane/cli/internal/api"
)

// Organization is the organization a credential acts for, as the API reports
// it.
type Organization struct {
	ID   string
	Slug string
	Name string
}

// organizationDTO is the part of GET /Organization/GetOrganizationOverviewById
// this package reads. The endpoint answers for the organization the token
// belongs to and takes no argument, which is exactly the question "whose token
// is this".
type organizationDTO struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// CurrentOrganization asks the API which organization the client's token
// belongs to.
//
// A token is opaque: nothing in it can be read to learn its organization. This
// is the one request that turns a token into an organization, made when a token
// is stored at sign-in and, for a token supplied through the environment, the
// first time an invocation needs to know.
func CurrentOrganization(ctx context.Context, c *api.Client) (Organization, error) {
	var dto organizationDTO
	if err := c.Get(ctx, "/Organization/GetOrganizationOverviewById", &dto); err != nil {
		return Organization{}, err
	}
	return Organization{ID: dto.ID, Slug: dto.Slug, Name: dto.Name}, nil
}
