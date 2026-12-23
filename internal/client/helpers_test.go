package client_test

import (
	"errors"

	"github.com/AceitunoIO/terraform-provider-aceituno/internal/client"
)

func asAPIError(err error, target **client.APIError) bool {
	return errors.As(err, target)
}
