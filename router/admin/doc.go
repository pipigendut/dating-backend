package adminrouter

// General information for the admin API's Swagger document (make docs).

// @title           Swipee Admin API
// @version         1.0
// @description     API of the admin dashboard. Sign in at /auth/login, then send the access token as "Bearer <token>". Every endpoint lists the permission it needs in its route registration (router/admin/routes.go).
// @BasePath        /api/admin

// @securityDefinitions.apikey AdminBearer
// @in header
// @name Authorization
// @description Type 'Bearer ' followed by an admin access token.
