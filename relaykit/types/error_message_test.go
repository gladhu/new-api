package types

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCustomerFacingAzureContentFilterOmitsProvider(t *testing.T) {
	raw := "The response was filtered due to the prompt triggering Azure OpenAI’s content management policy. Please modify your prompt and retry. To learn more about our content filtering policies please read our documentation: https://go.microsoft.com/fwlink/?linkid=2198766"
	want := "The response was filtered by the content management policy. Please modify your prompt and retry."
	apiErr := WithOpenAIError(OpenAIError{
		Message: raw,
		Type:    "upstream_error",
		Code:    "content_filter",
	}, http.StatusBadRequest)

	assert.Equal(t, want, apiErr.ToOpenAIError().Message)
	assert.Equal(t, "status_code=400, "+want, apiErr.MaskSensitiveErrorWithStatusCode())
	assert.NotContains(t, apiErr.ToClaudeError().Message, "Azure")
	assert.Contains(t, apiErr.Error(), "Azure")
}

func TestCustomerFacingOtherAzureErrorsOmitProvider(t *testing.T) {
	apiErr := WithOpenAIError(OpenAIError{
		Message: "Azure deployment not found",
		Type:    "upstream_error",
		Code:    "DeploymentNotFound",
	}, http.StatusNotFound)

	assert.Equal(t, "*** deployment not found", apiErr.ToOpenAIError().Message)
	assert.Equal(t, "*** deployment not found", apiErr.ToClaudeError().Message)
	assert.Equal(t, "status_code=404, *** deployment not found", apiErr.MaskSensitiveErrorWithStatusCode())
	assert.Contains(t, apiErr.Error(), "Azure")
}
