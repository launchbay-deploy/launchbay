package dto

// PaginationParams represents pagination input parameters
type PaginationParams struct {
	Limit  int `query:"limit" default:"100" minimum:"1" maximum:"500" doc:"Maximum number of items to return (default: 100, max: 500)"`
	Offset int `query:"offset" default:"0" minimum:"0" doc:"Number of items to skip (default: 0)"`
}

// PaginationMeta represents pagination metadata in responses
type PaginationMeta struct {
	Total  int `json:"total" doc:"Total number of items available"`
	Limit  int `json:"limit" doc:"Number of items per page"`
	Offset int `json:"offset" doc:"Current offset"`
}

// PaginatedResponse is a generic wrapper for paginated responses
type PaginatedResponse[T any] struct {
	Data       []T            `json:"data"`
	Pagination PaginationMeta `json:"pagination"`
}

// NewPaginatedResponse creates a new paginated response
func NewPaginatedResponse[T any](data []T, total, limit, offset int) PaginatedResponse[T] {
	return PaginatedResponse[T]{
		Data: data,
		Pagination: PaginationMeta{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	}
}

// PaginatedResult represents a paginated result from the repository layer
type PaginatedResult[T any] struct {
	Items []T
	Total int
}
