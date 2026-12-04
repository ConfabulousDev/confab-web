package email

import "context"

// Test entry points: each resolves the provider phrase and renders in one call,
// the way SendShareInvitation does inline.

func composeSubject(ctx context.Context, params ShareInvitationParams) string {
	phrase := humanProviderLabel(ctx, params.Provider, params.ShareID, params.ToEmail)
	return subjectFor(params.SharerName, phrase)
}

func renderHTMLTemplate(params ShareInvitationParams, frontendURL string) (string, error) {
	phrase := humanProviderLabel(context.Background(), params.Provider, params.ShareID, params.ToEmail)
	return renderHTMLTemplateWithPhrase(params, phrase, frontendURL)
}

func renderTextTemplate(params ShareInvitationParams, frontendURL string) string {
	phrase := humanProviderLabel(context.Background(), params.Provider, params.ShareID, params.ToEmail)
	return renderTextTemplateWithPhrase(params, phrase, frontendURL)
}
