package kitutil

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMaskSensitiveInfoRewritesAzureContentFilter(t *testing.T) {
	raw := "The response was filtered due to the prompt triggering Azure OpenAI’s content management policy. Please modify your prompt and retry. To learn more about our content filtering policies please read our documentation: https://go.microsoft.com/fwlink/?linkid=2198766"

	got := MaskSensitiveInfo(raw)

	assert.Equal(t, neutralContentFilterMessage, got)
	assert.NotContains(t, got, "Azure")
	assert.NotContains(t, got, "http")
}

func TestMaskSensitiveInfoRewritesAzureContentFilterVariants(t *testing.T) {
	cases := []string{
		"The response was filtered due to the prompt triggering Azure OpenAI's content management policy. Please modify your prompt and retry.",
		"The response was filtered due to the completion triggering Azure OpenAI's content management policy.",
		"azure openai content filtering policy blocked this request",
	}
	for _, raw := range cases {
		got := MaskSensitiveInfo(raw)
		assert.Equal(t, neutralContentFilterMessage, got, raw)
		assert.NotContains(t, strings.ToLower(got), "azure")
	}
}

func TestMaskSensitiveInfoMasksOtherAzureErrors(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{
			raw:  "Azure deployment not found",
			want: "*** deployment not found",
		},
		{
			raw:  "request rejected by azure openai (AZURE_ENDPOINT)",
			want: "request rejected by *** openai (***_ENDPOINT)",
		},
		{
			raw:  "AzureOpenAI rate limit exceeded",
			want: "***OpenAI rate limit exceeded",
		},
	}
	for _, tc := range cases {
		got := MaskSensitiveInfo(tc.raw)
		assert.Equal(t, tc.want, got, tc.raw)
		assert.NotContains(t, strings.ToLower(got), "azure")
	}
}

func TestMaskSensitiveInfoStillMasksURLs(t *testing.T) {
	got := MaskSensitiveInfo("request failed: https://api.openai.com/v1/chat?key=secret")
	assert.NotContains(t, got, "openai")
	assert.NotContains(t, got, "secret")
	assert.Contains(t, got, "https://***.com/")
}
