package admindto

type SaveRoleRequest struct {
	Name        string   `json:"name" binding:"required"`
	Description string   `json:"description"`
	IsSuper     bool     `json:"is_super"`
	Permissions []string `json:"permissions"`
}
