package cli_test

import (
	"testing"

	"github.com/theorigamicorporation/rso-cli/internal/fakerso"
)

// The reason a refused input comes with is often in its fields only.
func TestRefusedFieldsAreTold(t *testing.T) {
	h := signedIn(t)
	h.api.Handle("createScheduledJob", func(map[string]any) (any, *fakerso.Error) {
		return nil, &fakerso.Error{Code: "VALIDATION_ERROR", Message: "The input is not valid", Extensions: map[string]any{
			"fields": []map[string]any{{"field": "memoryMb", "message": "64 to 8192", "code": "INVALID"}}}}
	})
	r := h.run("job", "create", "nightly", "--image", "x", "--cron", "0 2 * * *", "--memory", "1")
	h.wantCode(r, 2)
	contains(t, r.stderr, "memoryMb: 64 to 8192")
}
