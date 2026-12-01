package handler

import (
	"context"
	"launchbay/internal/dto"
	apperrors "launchbay/internal/errors"
	"launchbay/internal/middleware"
	"launchbay/internal/service"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// AuthHandler handles HTTP requests for authentication
type AuthHandler struct {
	service service.AuthService
}

// NewAuthHandler creates a new auth handler
func NewAuthHandler(service service.AuthService) *AuthHandler {
	return &AuthHandler{
		service: service,
	}
}

// GetAuthConfigInput defines the input for GetConfig
type GetAuthConfigInput struct{}

// GetAuthConfigOutput defines the output for GetConfig
type GetAuthConfigOutput struct {
	Body dto.AuthConfigResponseModel
}

// GetConfig handles GET /auth/config
func (h *AuthHandler) GetConfig(ctx context.Context, input *GetAuthConfigInput) (*GetAuthConfigOutput, error) {
	return &GetAuthConfigOutput{Body: h.service.Config(ctx)}, nil
}

// ExchangeIDTokenInput defines the input for Exchange
type ExchangeIDTokenInput struct {
	Body dto.ExchangeIDTokenRequestModel
}

// ExchangeIDTokenOutput defines the output for Exchange
type ExchangeIDTokenOutput struct {
	Body dto.LoginResponseModel
}

// Exchange handles POST /auth/exchange
func (h *AuthHandler) Exchange(ctx context.Context, input *ExchangeIDTokenInput) (*ExchangeIDTokenOutput, error) {
	response, err := h.service.Exchange(ctx, input.Body)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	return &ExchangeIDTokenOutput{Body: *response}, nil
}

// ExchangeCodeInput defines the input for ExchangeCode
type ExchangeCodeInput struct {
	Body dto.ExchangeCodeRequestModel
}

// ExchangeCodeOutput defines the output for ExchangeCode
type ExchangeCodeOutput struct {
	Body dto.LoginResponseModel
}

// ExchangeCode handles POST /auth/exchange-code
func (h *AuthHandler) ExchangeCode(ctx context.Context, input *ExchangeCodeInput) (*ExchangeCodeOutput, error) {
	response, err := h.service.ExchangeCode(ctx, input.Body)
	if apperrors.IsValidationError(err) {
		return nil, huma.Error400BadRequest(err.Error())
	}
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	return &ExchangeCodeOutput{Body: *response}, nil
}

// LoginInput defines the input for Login
type LoginInput struct {
	Body dto.LoginRequestModel
}

// LoginOutput defines the output for Login
type LoginOutput struct {
	Body dto.LoginResponseModel
}

// Login handles POST /auth/login
func (h *AuthHandler) Login(ctx context.Context, input *LoginInput) (*LoginOutput, error) {
	response, err := h.service.Login(ctx, input.Body)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	return &LoginOutput{Body: *response}, nil
}

// RefreshTokenInput defines the input for RefreshToken
type RefreshTokenInput struct {
	Body dto.RefreshTokenRequestModel
}

// RefreshTokenOutput defines the output for RefreshToken
type RefreshTokenOutput struct {
	Body dto.LoginResponseModel
}

// RefreshToken handles POST /auth/refresh
func (h *AuthHandler) RefreshToken(ctx context.Context, input *RefreshTokenInput) (*RefreshTokenOutput, error) {
	response, err := h.service.RefreshToken(ctx, input.Body)
	if err != nil {
		return nil, huma.Error401Unauthorized(err.Error())
	}

	return &RefreshTokenOutput{Body: *response}, nil
}

// AuthGetMeInput defines the input for GetMe
type AuthGetMeInput struct {
	// No parameters - uses auth context
}

// AuthGetMeOutput defines the output for GetMe
type AuthGetMeOutput struct {
	Body dto.AuthMeResponseModel
}

// GetMe handles GET /auth/me
func (h *AuthHandler) GetMe(ctx context.Context, input *AuthGetMeInput) (*AuthGetMeOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	response, err := h.service.GetMe(ctx)
	if err != nil {
		return nil, huma.Error401Unauthorized(err.Error())
	}

	return &AuthGetMeOutput{Body: *response}, nil
}

// UpdateMySettingsInput defines the input for UpdateMySettings
type UpdateMySettingsInput struct {
	Body dto.UpdateUserSettingsRequestModel
}

// UpdateMySettingsOutput defines the output for UpdateMySettings
type UpdateMySettingsOutput struct {
	Body dto.UserSettingsResponseModel
}

// UpdateMySettings handles PUT /auth/me/settings
func (h *AuthHandler) UpdateMySettings(ctx context.Context, input *UpdateMySettingsInput) (*UpdateMySettingsOutput, error) {
	_, err := middleware.RequireAuth(ctx)
	if err != nil {
		return nil, middleware.ConvertToHumaError(err)
	}

	response, err := h.service.UpdateMySettings(ctx, input.Body)
	if err != nil {
		return nil, huma.Error400BadRequest(err.Error())
	}

	return &UpdateMySettingsOutput{Body: *response}, nil
}

// RegisterRoutes registers the authentication routes with the API
func (h *AuthHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "get-auth-config",
		Method:      http.MethodGet,
		Path:        "/auth/config",
		Summary:     "Get sign-in configuration",
		Description: "How people sign in to this installation: its sign-in method and, for oidc, the identity provider to send them to",
		Tags:        []string{"Authentication"},
	}, h.GetConfig)

	huma.Register(api, huma.Operation{
		OperationID: "exchange-id-token",
		Method:      http.MethodPost,
		Path:        "/auth/exchange",
		Summary:     "Sign in with an ID token",
		Description: "Exchange an ID token from the identity provider for launchbay tokens. Only when the sign-in method is oidc; the person must already have been invited as a user with their email",
		Tags:        []string{"Authentication"},
	}, h.Exchange)

	huma.Register(api, huma.Operation{
		OperationID: "exchange-authorization-code",
		Method:      http.MethodPost,
		Path:        "/auth/exchange-code",
		Summary:     "Sign in with an authorization code",
		Description: "Have the API redeem an authorization code at the identity provider, with the installation's client secret, and exchange the resulting ID token for launchbay tokens. Only when the sign-in configuration's code_redemption is api",
		Tags:        []string{"Authentication"},
	}, h.ExchangeCode)

	huma.Register(api, huma.Operation{
		OperationID: "login",
		Method:      "POST",
		Path:        "/auth/login",
		Summary:     "Login with username and password",
		Description: "Authenticate a user and receive JWT tokens. Only when the sign-in method is password",
		Tags:        []string{"Authentication"},
	}, h.Login)

	huma.Register(api, huma.Operation{
		OperationID: "refresh-token",
		Method:      "POST",
		Path:        "/auth/refresh",
		Summary:     "Refresh access token",
		Description: "Use a refresh token to obtain a new access token",
		Tags:        []string{"Authentication"},
	}, h.RefreshToken)

	huma.Register(api, huma.Operation{
		OperationID: "get-me",
		Method:      "GET",
		Path:        "/auth/me",
		Summary:     "Get current user information",
		Description: "Returns information about the currently authenticated user",
		Tags:        []string{"Authentication"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
		},
	}, h.GetMe)

	huma.Register(api, huma.Operation{
		OperationID: "update-my-settings",
		Method:      http.MethodPut,
		Path:        "/auth/me/settings",
		Summary:     "Update current user settings",
		Description: "Update settings for the currently authenticated user",
		Tags:        []string{"Authentication"},
		Security: []map[string][]string{
			{"bearerAuth": {}},
		},
	}, h.UpdateMySettings)
}
