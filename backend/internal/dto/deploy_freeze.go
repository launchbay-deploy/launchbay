package dto

import (
	"time"

	"github.com/google/uuid"
)

// CreateDeployFreezeRequestModel is the request to freeze some of an
// application's deploy targets.
type CreateDeployFreezeRequestModel struct {
	Dimensions map[string][]string `json:"dimensions,omitempty" doc:"The deploy targets to freeze, named as a deployment rule's match names them: values within a dimension are OR'd, dimensions are AND'd, and a dimension left out matches every value. Empty or left out freezes every deploy target of the application. An open dimension cannot be named." example:"{\"environment\":[\"prod\"],\"region\":[\"us-east\"]}"`
	Reason     string              `json:"reason" minLength:"1" maxLength:"500" doc:"Why, shown to whoever is refused a deploy" example:"No prod deploys over Christmas"`
}

// DeployFreezeListResponseModel is a deploy freeze in list views.
type DeployFreezeListResponseModel struct {
	ID         uuid.UUID           `json:"id"`
	Dimensions map[string][]string `json:"dimensions" doc:"The deploy targets it covers: values within a dimension are OR'd, dimensions are AND'd, and a dimension left out matches every value. Empty when it covers every deploy target."`
	Reason     string              `json:"reason"`
	CreatedBy  string              `json:"created_by" doc:"Who created it: the user's username, or the API key's prefix"`
	CreatedAt  time.Time           `json:"created_at"`
}

// DeployFreezeDetailResponseModel is one deploy freeze, as creating it
// returns it. It has the list model's fields, so either converts to the
// other.
type DeployFreezeDetailResponseModel struct {
	ID         uuid.UUID           `json:"id"`
	Dimensions map[string][]string `json:"dimensions" doc:"The deploy targets it covers: values within a dimension are OR'd, dimensions are AND'd, and a dimension left out matches every value. Empty when it covers every deploy target."`
	Reason     string              `json:"reason"`
	CreatedBy  string              `json:"created_by" doc:"Who created it: the user's username, or the API key's prefix"`
	CreatedAt  time.Time           `json:"created_at"`
}
