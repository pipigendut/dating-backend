-- Admin dashboard: accounts, role-based access control, sessions and audit log.

CREATE TABLE roles (
    id UUID PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE,
    updated_at TIMESTAMP WITH TIME ZONE,
    name VARCHAR(100) NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    -- A super role holds every permission without listing them
    is_super BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE TABLE role_permissions (
    id UUID PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE,
    updated_at TIMESTAMP WITH TIME ZONE,
    role_id UUID NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    permission VARCHAR(100) NOT NULL
);
CREATE UNIQUE INDEX idx_role_permission ON role_permissions(role_id, permission);

CREATE TABLE admins (
    id UUID PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE,
    updated_at TIMESTAMP WITH TIME ZONE,
    email VARCHAR(255) NOT NULL UNIQUE,
    name VARCHAR(255) NOT NULL,
    password_hash TEXT NOT NULL,
    role_id UUID NOT NULL REFERENCES roles(id),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    last_login_at TIMESTAMP WITH TIME ZONE,
    failed_login_count INT NOT NULL DEFAULT 0,
    locked_until TIMESTAMP WITH TIME ZONE
);
CREATE INDEX idx_admins_role_id ON admins(role_id);

CREATE TABLE admin_sessions (
    id UUID PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE,
    updated_at TIMESTAMP WITH TIME ZONE,
    admin_id UUID NOT NULL REFERENCES admins(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    expires_at TIMESTAMP WITH TIME ZONE NOT NULL,
    revoked_at TIMESTAMP WITH TIME ZONE,
    user_agent TEXT NOT NULL DEFAULT '',
    ip VARCHAR(64) NOT NULL DEFAULT ''
);
CREATE INDEX idx_admin_sessions_admin_id ON admin_sessions(admin_id);
CREATE INDEX idx_admin_sessions_expires_at ON admin_sessions(expires_at);

CREATE TABLE admin_audit_logs (
    id UUID PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL,
    admin_id UUID REFERENCES admins(id) ON DELETE SET NULL,
    action VARCHAR(100) NOT NULL,
    target_type VARCHAR(50) NOT NULL DEFAULT '',
    target_id VARCHAR(100) NOT NULL DEFAULT '',
    details JSONB,
    ip VARCHAR(64) NOT NULL DEFAULT ''
);
CREATE INDEX idx_admin_audit_logs_created_at ON admin_audit_logs(created_at);
CREATE INDEX idx_admin_audit_logs_admin_id ON admin_audit_logs(admin_id);
CREATE INDEX idx_admin_audit_logs_action ON admin_audit_logs(action);
CREATE INDEX idx_admin_audit_logs_target ON admin_audit_logs(target_type, target_id);

-- Face verification requests (KYC). Decided automatically or by an admin,
-- depending on the face_verification_mode app config.
CREATE TABLE verification_requests (
    id UUID PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE,
    updated_at TIMESTAMP WITH TIME ZONE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    selfie_media_id UUID NOT NULL REFERENCES media(id),
    mode VARCHAR(20) NOT NULL,
    status VARCHAR(20) NOT NULL,
    score DOUBLE PRECISION,
    reviewed_by UUID REFERENCES admins(id) ON DELETE SET NULL,
    reviewed_at TIMESTAMP WITH TIME ZONE,
    review_note TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_verification_requests_user_id ON verification_requests(user_id);
CREATE INDEX idx_verification_requests_status ON verification_requests(status, created_at);
-- At most one pending request per user
CREATE UNIQUE INDEX idx_verification_requests_one_pending ON verification_requests(user_id) WHERE status = 'pending';

-- Advertisements can use an image uploaded from the dashboard
ALTER TABLE advertisements ADD COLUMN media_id UUID REFERENCES media(id) ON DELETE SET NULL;
CREATE INDEX idx_advertisements_media_id ON advertisements(media_id);

-- Ban metadata on users
ALTER TABLE users ADD COLUMN banned_at TIMESTAMP WITH TIME ZONE;
ALTER TABLE users ADD COLUMN ban_reason TEXT NOT NULL DEFAULT '';
