-- Swipee database schema.

CREATE TABLE admin_audit_logs (
    id uuid NOT NULL,
    created_at timestamp with time zone NOT NULL,
    admin_id uuid,
    action character varying(100) NOT NULL,
    target_type character varying(50) DEFAULT ''::character varying NOT NULL,
    target_id character varying(100) DEFAULT ''::character varying NOT NULL,
    details jsonb,
    ip character varying(64) DEFAULT ''::character varying NOT NULL
);

CREATE TABLE admin_recovery_codes (
    id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    admin_id uuid NOT NULL,
    code_hash text NOT NULL,
    used_at timestamp with time zone
);

CREATE TABLE admin_sessions (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    admin_id uuid NOT NULL,
    token_hash text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    revoked_at timestamp with time zone,
    user_agent text DEFAULT ''::text NOT NULL,
    ip character varying(64) DEFAULT ''::character varying NOT NULL,
    family_id uuid NOT NULL,
    signed_in_at timestamp with time zone NOT NULL,
    ended_at timestamp with time zone
);

CREATE TABLE admins (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    email character varying(255) NOT NULL,
    name character varying(255) NOT NULL,
    password_hash text NOT NULL,
    role_id uuid NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    last_login_at timestamp with time zone,
    failed_login_count integer DEFAULT 0 NOT NULL,
    locked_until timestamp with time zone,
    totp_secret text,
    totp_enabled_at timestamp with time zone,
    totp_last_step bigint
);

CREATE TABLE app_configs (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    key character varying(255),
    value jsonb,
    description text
);

CREATE TABLE auth_providers (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    user_id uuid NOT NULL,
    provider character varying(255) NOT NULL,
    provider_user_id character varying(255) NOT NULL,
    email character varying(255) NOT NULL DEFAULT ''
);

CREATE TABLE conversation_participants (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    conversation_id uuid NOT NULL,
    user_id uuid NOT NULL,
    last_read_message_id uuid
);

CREATE TABLE conversations (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    deleted_at timestamp with time zone,
    type character varying(20) DEFAULT 'direct'::character varying,
    entity_id uuid,
    last_message_id uuid,
    last_message_at timestamp with time zone,
    visible_at timestamp with time zone,
    ended_entity1_id uuid,
    ended_entity2_id uuid,
    event_id uuid,
    event_entity1_id uuid,
    event_entity2_id uuid,
    CONSTRAINT chk_conversations_event_pair_order CHECK (((event_entity1_id IS NULL) OR (event_entity1_id < event_entity2_id)))
);

CREATE TABLE devices (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    user_id uuid NOT NULL,
    device_id character varying(255) NOT NULL,
    platform character varying(10) NOT NULL,
    device_name text DEFAULT ''::text NOT NULL,
    device_model text DEFAULT ''::text NOT NULL,
    os_version text DEFAULT ''::text NOT NULL,
    app_version text DEFAULT ''::text NOT NULL,
    user_agent text DEFAULT ''::text NOT NULL,
    fcm_token text,
    last_ip text DEFAULT ''::text NOT NULL,
    last_login_at timestamp with time zone NOT NULL,
    last_seen_at timestamp with time zone NOT NULL,
    signed_out_at timestamp with time zone,
    CONSTRAINT devices_platform_check CHECK (((platform)::text = ANY ((ARRAY['ios'::character varying, 'android'::character varying, 'web'::character varying])::text[])))
);

CREATE TABLE entities (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    type character varying(20) NOT NULL
);

CREATE TABLE entity_boosts (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    entity_id uuid NOT NULL,
    started_at timestamp with time zone,
    expires_at timestamp with time zone
);

CREATE TABLE entity_impressions (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    viewer_entity_id uuid NOT NULL,
    shown_entity_id uuid NOT NULL,
    shown_at timestamp with time zone DEFAULT now()
);

CREATE TABLE entity_unmatches (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    swiper_entity_id uuid NOT NULL,
    target_entity_id uuid NOT NULL
);

CREATE TABLE event_comments (
    id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    event_id uuid NOT NULL,
    target_entity_id uuid NOT NULL,
    author_user_id uuid NOT NULL,
    parent_id uuid,
    body text NOT NULL,
    deleted_at timestamp with time zone,
    deleted_by_user_id uuid,
    deleted_by_admin_id uuid,
    CONSTRAINT event_comments_body_check CHECK (((char_length(body) >= 1) AND (char_length(body) <= 1000)))
);

CREATE TABLE event_invites (
    id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    event_id uuid NOT NULL,
    inviter_user_id uuid,
    invitee_user_id uuid NOT NULL,
    status character varying(20) DEFAULT 'pending'::character varying NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    responded_at timestamp with time zone,
    CONSTRAINT event_invites_status_check CHECK (((status)::text = ANY ((ARRAY['pending'::character varying, 'accepted'::character varying, 'declined'::character varying, 'revoked'::character varying])::text[])))
);

CREATE TABLE event_likes (
    event_id uuid NOT NULL,
    liker_entity_id uuid NOT NULL,
    liked_entity_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT chk_event_likes_not_self CHECK ((liker_entity_id <> liked_entity_id))
);

CREATE TABLE event_matches (
    id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    event_id uuid NOT NULL,
    entity1_id uuid NOT NULL,
    entity2_id uuid NOT NULL,
    CONSTRAINT chk_event_matches_order CHECK ((entity1_id < entity2_id))
);

CREATE TABLE event_organizers (
    event_id uuid NOT NULL,
    user_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    added_by_admin_id uuid
);

CREATE TABLE event_join_requests (
    id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    event_id uuid NOT NULL,
    user_id uuid NOT NULL,
    via character varying(10) NOT NULL,
    status character varying(20) DEFAULT 'pending'::character varying NOT NULL,
    decided_at timestamp with time zone,
    decided_by_user_id uuid,
    CONSTRAINT event_join_requests_status_check CHECK (((status)::text = ANY ((ARRAY['pending'::character varying, 'approved'::character varying, 'rejected'::character varying, 'cancelled'::character varying])::text[]))),
    CONSTRAINT event_join_requests_via_check CHECK (((via)::text = ANY ((ARRAY['list'::character varying, 'link'::character varying, 'code'::character varying])::text[])))
);

CREATE TABLE event_participants (
    id uuid NOT NULL,
    event_id uuid NOT NULL,
    entity_id uuid NOT NULL,
    joined_at timestamp with time zone DEFAULT now() NOT NULL,
    invite_id uuid,
    join_request_id uuid,
    removed_at timestamp with time zone,
    removed_by_user_id uuid,
    removed_by_admin_id uuid
);

CREATE TABLE event_results (
    event_id uuid NOT NULL,
    entity_id uuid NOT NULL,
    likes integer NOT NULL,
    rank integer NOT NULL,
    reached_at timestamp with time zone NOT NULL
);

CREATE TABLE events (
    id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    title character varying(120) NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    location text DEFAULT ''::text NOT NULL,
    city character varying(60) DEFAULT ''::character varying NOT NULL,
    cover_media_id uuid,
    starts_at timestamp with time zone NOT NULL,
    ends_at timestamp with time zone NOT NULL,
    status character varying(20) DEFAULT 'draft'::character varying NOT NULL,
    quota integer NOT NULL,
    max_quota integer NOT NULL,
    visibility character varying(10) DEFAULT 'private'::character varying NOT NULL,
    share_token character varying(64),
    invite_code character(8),
    primary_color character(7) NOT NULL,
    secondary_color character(7) NOT NULL,
    participant_kind character varying(20) DEFAULT 'user'::character varying NOT NULL,
    settings jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_by_admin_id uuid,
    published_at timestamp with time zone,
    started_at timestamp with time zone,
    ended_at timestamp with time zone,
    cancelled_at timestamp with time zone,
    CONSTRAINT chk_events_quota CHECK ((max_quota >= quota)),
    CONSTRAINT chk_events_times CHECK ((ends_at > starts_at)),
    CONSTRAINT events_participant_kind_check CHECK (((participant_kind)::text = 'user'::text)),
    CONSTRAINT events_primary_color_check CHECK ((primary_color ~ '^#[0-9A-F]{6}$'::text)),
    CONSTRAINT events_quota_check CHECK ((quota > 0)),
    CONSTRAINT events_secondary_color_check CHECK ((secondary_color ~ '^#[0-9A-F]{6}$'::text)),
    CONSTRAINT events_status_check CHECK (((status)::text = ANY ((ARRAY['draft'::character varying, 'published'::character varying, 'ongoing'::character varying, 'ended'::character varying, 'cancelled'::character varying])::text[]))),
    CONSTRAINT events_visibility_check CHECK (((visibility)::text = ANY ((ARRAY['public'::character varying, 'private'::character varying])::text[])))
);

CREATE TABLE group_invites (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    group_id uuid NOT NULL,
    inviter_id uuid NOT NULL,
    token character varying(255) NOT NULL,
    expires_at timestamp with time zone,
    used_at timestamp with time zone
);

CREATE TABLE group_members (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    group_id uuid NOT NULL,
    user_id uuid NOT NULL,
    is_admin boolean DEFAULT false
);

CREATE TABLE groups (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    entity_id uuid NOT NULL,
    name character varying(255) NOT NULL,
    created_by uuid NOT NULL
);

CREATE TABLE jobs (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    type character varying(255) NOT NULL,
    status character varying(20) DEFAULT 'pending'::character varying,
    payload jsonb,
    reference_id uuid,
    reference_type character varying(255),
    source character varying(255),
    error_message text,
    attempts integer DEFAULT 0,
    max_attempts integer DEFAULT 3,
    processed_at timestamp with time zone
);

CREATE TABLE master_genders (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    code character varying(255),
    name text,
    icon text,
    is_active boolean DEFAULT true
);

CREATE TABLE master_interests (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    name text,
    icon text,
    is_active boolean DEFAULT true
);

CREATE TABLE master_languages (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    code character varying(255),
    name text,
    icon text,
    is_active boolean DEFAULT true
);

CREATE TABLE master_relationship_types (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    code character varying(255),
    name text,
    icon text,
    is_active boolean DEFAULT true
);

CREATE TABLE matches (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    entity1_id uuid NOT NULL,
    entity2_id uuid NOT NULL
);

CREATE TABLE media (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    owner_id uuid,
    purpose character varying(50) NOT NULL,
    kind character varying(20) NOT NULL,
    visibility character varying(20) NOT NULL,
    status character varying(20) NOT NULL,
    storage character varying(50) NOT NULL,
    bucket text DEFAULT ''::text NOT NULL,
    object_key text NOT NULL,
    mime_type character varying(100) DEFAULT ''::character varying NOT NULL,
    size_bytes bigint DEFAULT 0 NOT NULL,
    width integer,
    height integer,
    duration_ms integer,
    attached_at timestamp with time zone,
    blurred_preview text DEFAULT ''::text NOT NULL
);

CREATE TABLE message_reads (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    message_id uuid NOT NULL,
    user_id uuid NOT NULL,
    conversation_id uuid NOT NULL
);

CREATE TABLE messages (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    deleted_at timestamp with time zone,
    conversation_id uuid NOT NULL,
    sender_id uuid NOT NULL,
    type character varying(20) NOT NULL,
    status character varying(20) DEFAULT 'sent'::character varying,
    content text,
    reply_to_id uuid,
    metadata jsonb,
    media_id uuid
);

CREATE TABLE notification_settings (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    type character varying(255) NOT NULL,
    title text NOT NULL,
    description text,
    is_enable boolean DEFAULT true
);

CREATE TABLE photos (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    user_id uuid NOT NULL,
    media_id uuid NOT NULL,
    is_main boolean,
    sort_order integer
);

-- One-time codes emailed to prove an address: at email sign-up, and to
-- reset a password. Only the latest code of an email and purpose counts.
CREATE TABLE email_codes (
    id uuid NOT NULL,
    created_at timestamp with time zone NOT NULL,
    email character varying(255) NOT NULL,
    purpose character varying(20) NOT NULL,
    code_hash text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    consumed_at timestamp with time zone,
    CONSTRAINT email_codes_purpose_check CHECK (((purpose)::text = ANY ((ARRAY['sign_up'::character varying, 'password_reset'::character varying])::text[])))
);

CREATE TABLE refresh_tokens (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    user_id uuid NOT NULL,
    device_id uuid NOT NULL,
    token_hash text,
    expires_at timestamp with time zone,
    revoked_at timestamp with time zone
);

CREATE TABLE role_permissions (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    role_id uuid NOT NULL,
    permission character varying(100) NOT NULL
);

CREATE TABLE roles (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    name character varying(100) NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    is_super boolean DEFAULT false NOT NULL
);

CREATE TABLE subscription_plan_features (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    plan_id uuid NOT NULL,
    feature_key character varying(255) NOT NULL,
    is_active boolean DEFAULT true,
    category character varying(50) DEFAULT 'General'::character varying,
    icon text,
    display_title text,
    is_consumable boolean DEFAULT false,
    amount integer DEFAULT 0
);

CREATE TABLE subscription_plans (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    name character varying(255) NOT NULL,
    is_active boolean DEFAULT true,
    rank integer DEFAULT 0 NOT NULL
);

CREATE TABLE swipes (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    swiper_entity_id uuid NOT NULL,
    swiped_entity_id uuid NOT NULL,
    direction character varying(20) NOT NULL,
    is_boosted boolean DEFAULT false,
    ranking_score double precision DEFAULT 0,
    priority_score integer DEFAULT 0,
    processed_at timestamp with time zone,
    cleared_like_direction character varying(20),
    cleared_like_at timestamp with time zone
);

CREATE TABLE user_blocks (
    id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    blocker_user_id uuid NOT NULL,
    blocked_entity_id uuid NOT NULL
);

CREATE TABLE user_consumables (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    user_id uuid NOT NULL,
    item_type character varying(255) NOT NULL,
    amount integer DEFAULT 0,
    last_used_at timestamp with time zone
);

CREATE TABLE user_interested_genders (
    user_id uuid NOT NULL,
    gender_id uuid NOT NULL
);

CREATE TABLE user_interests (
    user_id uuid NOT NULL,
    interest_id uuid NOT NULL
);

CREATE TABLE user_languages (
    user_id uuid NOT NULL,
    language_id uuid NOT NULL
);

CREATE TABLE user_notification_settings (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    user_id uuid NOT NULL,
    notification_setting_id uuid NOT NULL,
    is_enable boolean DEFAULT true
);

CREATE TABLE user_reports (
    id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    reporter_user_id uuid NOT NULL,
    reported_entity_id uuid NOT NULL,
    reason character varying(40) NOT NULL,
    details text DEFAULT ''::text NOT NULL,
    conversation_id uuid,
    evidence jsonb,
    status character varying(20) DEFAULT 'open'::character varying NOT NULL,
    resolved_at timestamp with time zone,
    resolved_by_admin_id uuid,
    resolution_note text DEFAULT ''::text NOT NULL,
    action_user_id uuid,
    target_type character varying(20) DEFAULT ''::character varying NOT NULL,
    target_name text DEFAULT ''::text NOT NULL,
    target_user_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    event_id uuid,
    event_comment_id uuid,
    CONSTRAINT user_reports_reason_check CHECK (((reason)::text = ANY ((ARRAY['fake_profile'::character varying, 'inappropriate_content'::character varying, 'harassment'::character varying, 'scam'::character varying, 'underage'::character varying, 'other'::character varying])::text[]))),
    CONSTRAINT user_reports_status_check CHECK (((status)::text = ANY ((ARRAY['open'::character varying, 'dismissed'::character varying, 'actioned'::character varying])::text[])))
);

CREATE TABLE user_subscriptions (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    deleted_at timestamp with time zone,
    user_id uuid NOT NULL,
    plan_id uuid NOT NULL,
    started_at timestamp with time zone,
    expired_at timestamp with time zone,
    is_active boolean DEFAULT true,
    source character varying(10) NOT NULL,
    promotion_id uuid,
    order_id uuid,
    renews boolean DEFAULT false NOT NULL,
    store_platform character varying(10),
    carried_days integer DEFAULT 0 NOT NULL,
    reminded_for timestamp with time zone,
    CONSTRAINT user_subscriptions_carried_days_check CHECK ((carried_days >= 0)),
    CONSTRAINT user_subscriptions_store_platform_check CHECK (((store_platform IS NULL) OR ((store_platform)::text = ANY ((ARRAY['ios'::character varying, 'android'::character varying])::text[])))),
    CONSTRAINT user_subscriptions_source_check CHECK (((source)::text = ANY ((ARRAY['paid'::character varying, 'admin'::character varying, 'promo'::character varying])::text[])))
);

CREATE TABLE users (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    deleted_at timestamp with time zone,
    entity_id uuid NOT NULL,
    email character varying(255),
    password_hash text,
    full_name text,
    date_of_birth timestamp with time zone,
    height_cm integer,
    bio text,
    location_city text,
    location_country text,
    latitude double precision,
    longitude double precision,
    gender_id uuid,
    relationship_type_id uuid,
    last_active_at timestamp with time zone,
    show_active boolean DEFAULT true NOT NULL,
    hidden_from_swipe boolean DEFAULT false NOT NULL,
    status text,
    verified_at timestamp with time zone,
    banned_at timestamp with time zone,
    ban_reason text DEFAULT ''::text NOT NULL,
    username character varying(20) NOT NULL,
    username_changed_at timestamp with time zone
);

CREATE TABLE verification_requests (
    id uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    user_id uuid NOT NULL,
    selfie_media_id uuid,
    mode character varying(20) NOT NULL,
    status character varying(20) NOT NULL,
    score double precision,
    reviewed_by uuid,
    reviewed_at timestamp with time zone,
    review_note text DEFAULT ''::text NOT NULL,
    selfie_deleted_at timestamp with time zone,
    selfie_deleted_by uuid
);

ALTER TABLE ONLY admin_audit_logs
    ADD CONSTRAINT admin_audit_logs_pkey PRIMARY KEY (id);

ALTER TABLE ONLY admin_recovery_codes
    ADD CONSTRAINT admin_recovery_codes_pkey PRIMARY KEY (id);

ALTER TABLE ONLY admin_sessions
    ADD CONSTRAINT admin_sessions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY admin_sessions
    ADD CONSTRAINT admin_sessions_token_hash_key UNIQUE (token_hash);

ALTER TABLE ONLY admins
    ADD CONSTRAINT admins_email_key UNIQUE (email);

ALTER TABLE ONLY admins
    ADD CONSTRAINT admins_pkey PRIMARY KEY (id);

ALTER TABLE ONLY app_configs
    ADD CONSTRAINT app_configs_key_key UNIQUE (key);

ALTER TABLE ONLY app_configs
    ADD CONSTRAINT app_configs_pkey PRIMARY KEY (id);

ALTER TABLE ONLY auth_providers
    ADD CONSTRAINT auth_providers_pkey PRIMARY KEY (id);

ALTER TABLE ONLY email_codes
    ADD CONSTRAINT email_codes_pkey PRIMARY KEY (id);

ALTER TABLE ONLY conversation_participants
    ADD CONSTRAINT conversation_participants_pkey PRIMARY KEY (id);

ALTER TABLE ONLY conversations
    ADD CONSTRAINT conversations_pkey PRIMARY KEY (id);

ALTER TABLE ONLY devices
    ADD CONSTRAINT devices_pkey PRIMARY KEY (id);

ALTER TABLE ONLY entities
    ADD CONSTRAINT entities_pkey PRIMARY KEY (id);

ALTER TABLE ONLY entity_boosts
    ADD CONSTRAINT entity_boosts_pkey PRIMARY KEY (id);

ALTER TABLE ONLY entity_impressions
    ADD CONSTRAINT entity_impressions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY entity_unmatches
    ADD CONSTRAINT entity_unmatches_pkey PRIMARY KEY (id);

ALTER TABLE ONLY event_comments
    ADD CONSTRAINT event_comments_pkey PRIMARY KEY (id);

ALTER TABLE ONLY event_invites
    ADD CONSTRAINT event_invites_pkey PRIMARY KEY (id);

ALTER TABLE ONLY event_join_requests
    ADD CONSTRAINT event_join_requests_pkey PRIMARY KEY (id);

ALTER TABLE ONLY event_likes
    ADD CONSTRAINT event_likes_pkey PRIMARY KEY (event_id, liker_entity_id, liked_entity_id);

ALTER TABLE ONLY event_matches
    ADD CONSTRAINT event_matches_pkey PRIMARY KEY (id);

ALTER TABLE ONLY event_organizers
    ADD CONSTRAINT event_organizers_pkey PRIMARY KEY (event_id, user_id);

ALTER TABLE ONLY event_participants
    ADD CONSTRAINT event_participants_pkey PRIMARY KEY (id);

ALTER TABLE ONLY event_results
    ADD CONSTRAINT event_results_pkey PRIMARY KEY (event_id, entity_id);

ALTER TABLE ONLY events
    ADD CONSTRAINT events_pkey PRIMARY KEY (id);

ALTER TABLE ONLY events
    ADD CONSTRAINT events_share_token_key UNIQUE (share_token);

ALTER TABLE ONLY events
    ADD CONSTRAINT events_invite_code_key UNIQUE (invite_code);

ALTER TABLE ONLY group_invites
    ADD CONSTRAINT group_invites_pkey PRIMARY KEY (id);

ALTER TABLE ONLY group_invites
    ADD CONSTRAINT group_invites_token_key UNIQUE (token);

ALTER TABLE ONLY group_members
    ADD CONSTRAINT group_members_pkey PRIMARY KEY (id);

ALTER TABLE ONLY groups
    ADD CONSTRAINT groups_pkey PRIMARY KEY (id);

ALTER TABLE ONLY jobs
    ADD CONSTRAINT jobs_pkey PRIMARY KEY (id);

ALTER TABLE ONLY master_genders
    ADD CONSTRAINT master_genders_code_key UNIQUE (code);

ALTER TABLE ONLY master_genders
    ADD CONSTRAINT master_genders_pkey PRIMARY KEY (id);

ALTER TABLE ONLY master_interests
    ADD CONSTRAINT master_interests_pkey PRIMARY KEY (id);

ALTER TABLE ONLY master_languages
    ADD CONSTRAINT master_languages_code_key UNIQUE (code);

ALTER TABLE ONLY master_languages
    ADD CONSTRAINT master_languages_pkey PRIMARY KEY (id);

ALTER TABLE ONLY master_relationship_types
    ADD CONSTRAINT master_relationship_types_code_key UNIQUE (code);

ALTER TABLE ONLY master_relationship_types
    ADD CONSTRAINT master_relationship_types_pkey PRIMARY KEY (id);

ALTER TABLE ONLY matches
    ADD CONSTRAINT matches_pkey PRIMARY KEY (id);

ALTER TABLE ONLY media
    ADD CONSTRAINT media_pkey PRIMARY KEY (id);

ALTER TABLE ONLY message_reads
    ADD CONSTRAINT message_reads_pkey PRIMARY KEY (id);

ALTER TABLE ONLY messages
    ADD CONSTRAINT messages_pkey PRIMARY KEY (id);

ALTER TABLE ONLY notification_settings
    ADD CONSTRAINT notification_settings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY notification_settings
    ADD CONSTRAINT notification_settings_type_key UNIQUE (type);

ALTER TABLE ONLY photos
    ADD CONSTRAINT photos_pkey PRIMARY KEY (id);

ALTER TABLE ONLY refresh_tokens
    ADD CONSTRAINT refresh_tokens_pkey PRIMARY KEY (id);

ALTER TABLE ONLY refresh_tokens
    ADD CONSTRAINT refresh_tokens_token_hash_key UNIQUE (token_hash);

ALTER TABLE ONLY role_permissions
    ADD CONSTRAINT role_permissions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY roles
    ADD CONSTRAINT roles_name_key UNIQUE (name);

ALTER TABLE ONLY roles
    ADD CONSTRAINT roles_pkey PRIMARY KEY (id);

ALTER TABLE ONLY subscription_plan_features
    ADD CONSTRAINT subscription_plan_features_pkey PRIMARY KEY (id);

ALTER TABLE ONLY subscription_plans
    ADD CONSTRAINT subscription_plans_name_key UNIQUE (name);

ALTER TABLE ONLY subscription_plans
    ADD CONSTRAINT subscription_plans_pkey PRIMARY KEY (id);

ALTER TABLE ONLY swipes
    ADD CONSTRAINT swipes_pkey PRIMARY KEY (id);

ALTER TABLE ONLY event_matches
    ADD CONSTRAINT uq_event_matches UNIQUE (event_id, entity1_id, entity2_id);

ALTER TABLE ONLY event_participants
    ADD CONSTRAINT uq_event_participants UNIQUE (event_id, entity_id);

ALTER TABLE ONLY user_blocks
    ADD CONSTRAINT uq_user_blocks UNIQUE (blocker_user_id, blocked_entity_id);

ALTER TABLE ONLY user_blocks
    ADD CONSTRAINT user_blocks_pkey PRIMARY KEY (id);

ALTER TABLE ONLY user_consumables
    ADD CONSTRAINT user_consumables_pkey PRIMARY KEY (id);

ALTER TABLE ONLY user_interested_genders
    ADD CONSTRAINT user_interested_genders_pkey PRIMARY KEY (user_id, gender_id);

ALTER TABLE ONLY user_interests
    ADD CONSTRAINT user_interests_pkey PRIMARY KEY (user_id, interest_id);

ALTER TABLE ONLY user_languages
    ADD CONSTRAINT user_languages_pkey PRIMARY KEY (user_id, language_id);

ALTER TABLE ONLY user_notification_settings
    ADD CONSTRAINT user_notification_settings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY user_reports
    ADD CONSTRAINT user_reports_pkey PRIMARY KEY (id);

ALTER TABLE ONLY user_subscriptions
    ADD CONSTRAINT user_subscriptions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY users
    ADD CONSTRAINT users_email_key UNIQUE (email);

ALTER TABLE ONLY users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);

ALTER TABLE ONLY verification_requests
    ADD CONSTRAINT verification_requests_pkey PRIMARY KEY (id);

CREATE INDEX idx_admin_audit_logs_action ON admin_audit_logs USING btree (action);

CREATE INDEX idx_admin_audit_logs_admin_id ON admin_audit_logs USING btree (admin_id);

CREATE INDEX idx_admin_audit_logs_created_at ON admin_audit_logs USING btree (created_at);

CREATE INDEX idx_admin_audit_logs_target ON admin_audit_logs USING btree (target_type, target_id);

CREATE INDEX idx_admin_recovery_codes_admin_id ON admin_recovery_codes USING btree (admin_id);

CREATE INDEX idx_admin_sessions_admin_id ON admin_sessions USING btree (admin_id);

CREATE INDEX idx_admin_sessions_expires_at ON admin_sessions USING btree (expires_at);

CREATE INDEX idx_admin_sessions_family_id ON admin_sessions USING btree (family_id);

CREATE INDEX idx_admins_role_id ON admins USING btree (role_id);

CREATE INDEX idx_app_configs_created_at ON app_configs USING btree (created_at);

CREATE INDEX idx_app_configs_updated_at ON app_configs USING btree (updated_at);

CREATE INDEX idx_auth_providers_created_at ON auth_providers USING btree (created_at);

CREATE INDEX idx_auth_providers_updated_at ON auth_providers USING btree (updated_at);

CREATE INDEX idx_auth_providers_user_id ON auth_providers USING btree (user_id);

CREATE INDEX idx_conv_created ON messages USING btree (conversation_id, created_at);

CREATE UNIQUE INDEX idx_conv_user ON conversation_participants USING btree (conversation_id, user_id);

CREATE INDEX idx_conversation_participants_conversation_id ON conversation_participants USING btree (conversation_id);

CREATE INDEX idx_conversation_participants_created_at ON conversation_participants USING btree (created_at);

CREATE INDEX idx_conversation_participants_last_read_message_id ON conversation_participants USING btree (last_read_message_id);

CREATE INDEX idx_conversation_participants_updated_at ON conversation_participants USING btree (updated_at);

CREATE INDEX idx_conversation_participants_user_id ON conversation_participants USING btree (user_id);

CREATE INDEX idx_conversations_created_at ON conversations USING btree (created_at);

CREATE INDEX idx_conversations_deleted_at ON conversations USING btree (deleted_at);

CREATE INDEX idx_conversations_ended_entity1 ON conversations USING btree (ended_entity1_id) WHERE (ended_entity1_id IS NOT NULL);

CREATE INDEX idx_conversations_ended_entity2 ON conversations USING btree (ended_entity2_id) WHERE (ended_entity2_id IS NOT NULL);

CREATE INDEX idx_conversations_entity_id ON conversations USING btree (entity_id);

CREATE UNIQUE INDEX uq_conversations_event_pair ON conversations USING btree (event_id, event_entity1_id, event_entity2_id) WHERE ((deleted_at IS NULL) AND (event_entity1_id IS NOT NULL));

CREATE INDEX idx_conversations_last_message_at ON conversations USING btree (last_message_at);

CREATE INDEX idx_conversations_last_message_id ON conversations USING btree (last_message_id);

CREATE INDEX idx_conversations_type ON conversations USING btree (type);

CREATE INDEX idx_conversations_updated_at ON conversations USING btree (updated_at);

CREATE INDEX idx_conversations_visible_at ON conversations USING btree (visible_at);

CREATE UNIQUE INDEX idx_device_user ON devices USING btree (user_id, device_id);

CREATE INDEX idx_devices_created_at ON devices USING btree (created_at);

CREATE INDEX idx_devices_updated_at ON devices USING btree (updated_at);

CREATE INDEX idx_devices_user_id ON devices USING btree (user_id);

-- The devices that receive push notifications.
CREATE INDEX idx_devices_push ON devices USING btree (user_id) WHERE ((signed_out_at IS NULL) AND (fcm_token IS NOT NULL));

CREATE INDEX idx_entities_created_at ON entities USING btree (created_at);

CREATE INDEX idx_entities_type ON entities USING btree (type);

CREATE INDEX idx_entities_updated_at ON entities USING btree (updated_at);

CREATE INDEX idx_entity_boosts_created_at ON entity_boosts USING btree (created_at);

CREATE INDEX idx_entity_boosts_entity_id ON entity_boosts USING btree (entity_id);

CREATE INDEX idx_entity_boosts_expires_at ON entity_boosts USING btree (expires_at);

CREATE INDEX idx_entity_boosts_started_at ON entity_boosts USING btree (started_at);

CREATE INDEX idx_entity_boosts_updated_at ON entity_boosts USING btree (updated_at);

CREATE INDEX idx_entity_impressions_created_at ON entity_impressions USING btree (created_at);

CREATE INDEX idx_entity_impressions_shown_at ON entity_impressions USING btree (shown_at);

CREATE INDEX idx_entity_impressions_shown_entity_id ON entity_impressions USING btree (shown_entity_id);

CREATE INDEX idx_entity_impressions_updated_at ON entity_impressions USING btree (updated_at);

CREATE INDEX idx_entity_impressions_viewer_entity_id ON entity_impressions USING btree (viewer_entity_id);

CREATE UNIQUE INDEX idx_entity_pair ON matches USING btree (entity1_id, entity2_id);

CREATE UNIQUE INDEX idx_entity_swipe ON swipes USING btree (swiper_entity_id, swiped_entity_id);

CREATE INDEX idx_entity_unmatches_created_at ON entity_unmatches USING btree (created_at);

CREATE INDEX idx_entity_unmatches_swiper_entity_id ON entity_unmatches USING btree (swiper_entity_id);

CREATE INDEX idx_entity_unmatches_target_entity_id ON entity_unmatches USING btree (target_entity_id);

CREATE INDEX idx_entity_unmatches_updated_at ON entity_unmatches USING btree (updated_at);

CREATE INDEX idx_event_comments_parent ON event_comments USING btree (parent_id) WHERE (parent_id IS NOT NULL);

CREATE INDEX idx_event_comments_target ON event_comments USING btree (event_id, target_entity_id, created_at);

CREATE INDEX idx_event_invites_event ON event_invites USING btree (event_id, created_at DESC);

CREATE INDEX idx_event_invites_invitee ON event_invites USING btree (invitee_user_id) WHERE ((status)::text = 'pending'::text);

CREATE INDEX idx_event_likes_liked ON event_likes USING btree (event_id, liked_entity_id);

CREATE INDEX idx_event_organizers_user ON event_organizers USING btree (user_id);

CREATE INDEX idx_event_participants_entity ON event_participants USING btree (entity_id);

CREATE INDEX idx_event_results_rank ON event_results USING btree (event_id, rank);

CREATE INDEX idx_events_status_starts ON events USING btree (status, starts_at);

CREATE INDEX idx_events_public ON events USING btree (starts_at) WHERE ((visibility)::text = 'public'::text);

CREATE INDEX idx_event_join_requests_event ON event_join_requests USING btree (event_id, status, created_at);

CREATE INDEX idx_event_join_requests_user ON event_join_requests USING btree (user_id, event_id, created_at DESC);

CREATE UNIQUE INDEX uq_event_join_requests_pending ON event_join_requests USING btree (event_id, user_id) WHERE ((status)::text = 'pending'::text);

CREATE INDEX idx_group_invites_created_at ON group_invites USING btree (created_at);

CREATE INDEX idx_group_invites_expires_at ON group_invites USING btree (expires_at);

CREATE INDEX idx_group_invites_group_id ON group_invites USING btree (group_id);

CREATE INDEX idx_group_invites_inviter_id ON group_invites USING btree (inviter_id);

CREATE INDEX idx_group_invites_updated_at ON group_invites USING btree (updated_at);

CREATE INDEX idx_group_invites_used_at ON group_invites USING btree (used_at);

CREATE INDEX idx_group_members_created_at ON group_members USING btree (created_at);

CREATE INDEX idx_group_members_group_id ON group_members USING btree (group_id);

CREATE INDEX idx_group_members_updated_at ON group_members USING btree (updated_at);

CREATE INDEX idx_group_members_user_id ON group_members USING btree (user_id);

CREATE UNIQUE INDEX idx_group_pair ON group_members USING btree (group_id, user_id);

CREATE INDEX idx_groups_created_at ON groups USING btree (created_at);

CREATE INDEX idx_groups_created_by ON groups USING btree (created_by);

CREATE INDEX idx_groups_entity_id ON groups USING btree (entity_id);

CREATE INDEX idx_groups_updated_at ON groups USING btree (updated_at);

CREATE INDEX idx_jobs_created_at ON jobs USING btree (created_at);

CREATE INDEX idx_jobs_processed_at ON jobs USING btree (processed_at);

CREATE INDEX idx_jobs_reference_id ON jobs USING btree (reference_id);

CREATE INDEX idx_jobs_reference_type ON jobs USING btree (reference_type);

CREATE INDEX idx_jobs_source ON jobs USING btree (source);

CREATE INDEX idx_jobs_status ON jobs USING btree (status);

CREATE INDEX idx_jobs_type ON jobs USING btree (type);

CREATE INDEX idx_jobs_updated_at ON jobs USING btree (updated_at);

CREATE INDEX idx_matches_created_at ON matches USING btree (created_at);

CREATE INDEX idx_matches_entity1_id ON matches USING btree (entity1_id);

CREATE INDEX idx_matches_entity2_id ON matches USING btree (entity2_id);

CREATE INDEX idx_matches_updated_at ON matches USING btree (updated_at);

CREATE INDEX idx_media_attached_at ON media USING btree (attached_at);

CREATE INDEX idx_media_created_at ON media USING btree (created_at);

CREATE INDEX idx_media_owner_id ON media USING btree (owner_id);

CREATE INDEX idx_media_purpose ON media USING btree (purpose);

CREATE INDEX idx_media_status ON media USING btree (status);

CREATE INDEX idx_media_updated_at ON media USING btree (updated_at);

CREATE INDEX idx_message_reads_conversation_id ON message_reads USING btree (conversation_id);

CREATE INDEX idx_message_reads_created_at ON message_reads USING btree (created_at);

CREATE INDEX idx_message_reads_message_id ON message_reads USING btree (message_id);

CREATE INDEX idx_message_reads_updated_at ON message_reads USING btree (updated_at);

CREATE INDEX idx_message_reads_user_id ON message_reads USING btree (user_id);

CREATE INDEX idx_messages_conversation_id ON messages USING btree (conversation_id);

CREATE INDEX idx_messages_created_at ON messages USING btree (created_at);

CREATE INDEX idx_messages_deleted_at ON messages USING btree (deleted_at);

CREATE INDEX idx_messages_deleted_at_purge ON messages USING btree (deleted_at) WHERE (deleted_at IS NOT NULL);

CREATE INDEX idx_messages_gif_provider ON messages USING btree (((metadata ->> 'gif_provider'::text))) WHERE ((metadata ->> 'gif_provider'::text) IS NOT NULL);

CREATE INDEX idx_messages_media_id ON messages USING btree (media_id);

CREATE INDEX idx_messages_metadata_gin ON messages USING gin (metadata);

CREATE INDEX idx_messages_reply_to_id ON messages USING btree (reply_to_id);

CREATE INDEX idx_messages_sender_id ON messages USING btree (sender_id);

CREATE INDEX idx_messages_status ON messages USING btree (status);

CREATE INDEX idx_messages_updated_at ON messages USING btree (updated_at);

CREATE INDEX idx_notification_settings_created_at ON notification_settings USING btree (created_at);

CREATE INDEX idx_notification_settings_updated_at ON notification_settings USING btree (updated_at);

CREATE INDEX idx_photos_created_at ON photos USING btree (created_at);

CREATE INDEX idx_photos_media_id ON photos USING btree (media_id);

CREATE INDEX idx_photos_updated_at ON photos USING btree (updated_at);

CREATE INDEX idx_photos_user_id ON photos USING btree (user_id);

CREATE UNIQUE INDEX idx_plan_feature ON subscription_plan_features USING btree (plan_id, feature_key);

CREATE UNIQUE INDEX idx_provider_user ON auth_providers USING btree (provider, provider_user_id);

CREATE INDEX idx_email_codes_email_purpose ON email_codes USING btree (email, purpose, created_at DESC);

CREATE UNIQUE INDEX idx_auth_providers_user_provider ON auth_providers USING btree (user_id, provider);

CREATE INDEX idx_refresh_tokens_created_at ON refresh_tokens USING btree (created_at);

CREATE INDEX idx_refresh_tokens_device_id ON refresh_tokens USING btree (device_id);

CREATE INDEX idx_refresh_tokens_expires_at ON refresh_tokens USING btree (expires_at);

CREATE INDEX idx_refresh_tokens_revoked_at ON refresh_tokens USING btree (revoked_at);

CREATE INDEX idx_refresh_tokens_updated_at ON refresh_tokens USING btree (updated_at);

CREATE INDEX idx_refresh_tokens_user_id ON refresh_tokens USING btree (user_id);

CREATE UNIQUE INDEX idx_role_permission ON role_permissions USING btree (role_id, permission);

CREATE INDEX idx_subscription_plan_features_created_at ON subscription_plan_features USING btree (created_at);

CREATE INDEX idx_subscription_plan_features_plan_id ON subscription_plan_features USING btree (plan_id);

CREATE INDEX idx_subscription_plan_features_updated_at ON subscription_plan_features USING btree (updated_at);

CREATE INDEX idx_subscription_plans_created_at ON subscription_plans USING btree (created_at);

CREATE INDEX idx_subscription_plans_updated_at ON subscription_plans USING btree (updated_at);

CREATE INDEX idx_swipes_created_at ON swipes USING btree (created_at);

CREATE INDEX idx_swipes_direction ON swipes USING btree (direction);

CREATE INDEX idx_swipes_is_boosted ON swipes USING btree (is_boosted);

CREATE INDEX idx_swipes_priority_score ON swipes USING btree (priority_score);

CREATE INDEX idx_swipes_processed_at ON swipes USING btree (processed_at);

CREATE INDEX idx_swipes_ranking_score ON swipes USING btree (ranking_score);

CREATE INDEX idx_swipes_swiped_entity_id ON swipes USING btree (swiped_entity_id);

CREATE INDEX idx_swipes_swiper_entity_id ON swipes USING btree (swiper_entity_id);

CREATE INDEX idx_swipes_updated_at ON swipes USING btree (updated_at);

CREATE INDEX idx_user_blocks_blocked_entity_id ON user_blocks USING btree (blocked_entity_id);

CREATE UNIQUE INDEX idx_user_cons ON user_consumables USING btree (user_id, item_type);

CREATE INDEX idx_user_consumables_created_at ON user_consumables USING btree (created_at);

CREATE INDEX idx_user_consumables_item_type ON user_consumables USING btree (item_type);

CREATE INDEX idx_user_consumables_last_used_at ON user_consumables USING btree (last_used_at);

CREATE INDEX idx_user_consumables_updated_at ON user_consumables USING btree (updated_at);

CREATE INDEX idx_user_consumables_user_id ON user_consumables USING btree (user_id);

CREATE INDEX idx_user_interested_genders_gender_id ON user_interested_genders USING btree (gender_id);

CREATE INDEX idx_user_interested_genders_user_id ON user_interested_genders USING btree (user_id);

CREATE INDEX idx_user_interests_interest_id ON user_interests USING btree (interest_id);

CREATE INDEX idx_user_interests_user_id ON user_interests USING btree (user_id);

CREATE INDEX idx_user_languages_language_id ON user_languages USING btree (language_id);

CREATE INDEX idx_user_languages_user_id ON user_languages USING btree (user_id);

CREATE UNIQUE INDEX idx_user_notif_setting ON user_notification_settings USING btree (user_id, notification_setting_id);

CREATE INDEX idx_user_notification_settings_created_at ON user_notification_settings USING btree (created_at);

CREATE INDEX idx_user_notification_settings_notification_setting_id ON user_notification_settings USING btree (notification_setting_id);

CREATE INDEX idx_user_notification_settings_updated_at ON user_notification_settings USING btree (updated_at);

CREATE INDEX idx_user_notification_settings_user_id ON user_notification_settings USING btree (user_id);

CREATE INDEX idx_user_reports_reported_entity ON user_reports USING btree (reported_entity_id);

CREATE INDEX idx_user_reports_status_created ON user_reports USING btree (status, created_at DESC);

CREATE INDEX idx_user_reports_target_user_ids ON user_reports USING gin (target_user_ids jsonb_path_ops);

CREATE UNIQUE INDEX idx_user_subs ON user_subscriptions USING btree (user_id);

CREATE INDEX idx_user_subscriptions_created_at ON user_subscriptions USING btree (created_at);

CREATE INDEX idx_user_subscriptions_deleted_at ON user_subscriptions USING btree (deleted_at);

CREATE INDEX idx_user_subscriptions_expired_at ON user_subscriptions USING btree (expired_at);

CREATE INDEX idx_user_subscriptions_is_active ON user_subscriptions USING btree (is_active);

CREATE INDEX idx_user_subscriptions_plan_id ON user_subscriptions USING btree (plan_id);

CREATE INDEX idx_user_subscriptions_started_at ON user_subscriptions USING btree (started_at);

CREATE INDEX idx_user_subscriptions_updated_at ON user_subscriptions USING btree (updated_at);

CREATE INDEX idx_user_subscriptions_user_id ON user_subscriptions USING btree (user_id);


CREATE INDEX idx_users_created_at ON users USING btree (created_at);

CREATE INDEX idx_users_date_of_birth ON users USING btree (date_of_birth);

CREATE INDEX idx_users_deleted_at ON users USING btree (deleted_at);

CREATE UNIQUE INDEX idx_users_username ON users USING btree (username) WHERE (deleted_at IS NULL);

CREATE INDEX idx_users_entity_id ON users USING btree (entity_id);

CREATE INDEX idx_users_gender_id ON users USING btree (gender_id);

CREATE INDEX idx_users_height_cm ON users USING btree (height_cm);

CREATE INDEX idx_users_last_active_at ON users USING btree (last_active_at);

CREATE INDEX idx_users_latitude ON users USING btree (latitude);

CREATE INDEX idx_users_longitude ON users USING btree (longitude);

CREATE INDEX idx_users_relationship_type_id ON users USING btree (relationship_type_id);

CREATE INDEX idx_users_status ON users USING btree (status);

CREATE INDEX idx_users_updated_at ON users USING btree (updated_at);

CREATE INDEX idx_users_verified_at ON users USING btree (verified_at);

CREATE UNIQUE INDEX idx_verification_requests_one_pending ON verification_requests USING btree (user_id) WHERE ((status)::text = 'pending'::text);

CREATE INDEX idx_verification_requests_status ON verification_requests USING btree (status, created_at);

CREATE INDEX idx_verification_requests_user_id ON verification_requests USING btree (user_id);

CREATE UNIQUE INDEX uq_event_invites_pending ON event_invites USING btree (event_id, invitee_user_id) WHERE ((status)::text = 'pending'::text);

CREATE UNIQUE INDEX uq_user_reports_open ON user_reports USING btree (reporter_user_id, reported_entity_id) WHERE ((status)::text = 'open'::text);

ALTER TABLE ONLY admin_audit_logs
    ADD CONSTRAINT admin_audit_logs_admin_id_fkey FOREIGN KEY (admin_id) REFERENCES admins(id) ON DELETE SET NULL;

ALTER TABLE ONLY admin_recovery_codes
    ADD CONSTRAINT admin_recovery_codes_admin_id_fkey FOREIGN KEY (admin_id) REFERENCES admins(id) ON DELETE CASCADE;

ALTER TABLE ONLY admin_sessions
    ADD CONSTRAINT admin_sessions_admin_id_fkey FOREIGN KEY (admin_id) REFERENCES admins(id) ON DELETE CASCADE;

ALTER TABLE ONLY admins
    ADD CONSTRAINT admins_role_id_fkey FOREIGN KEY (role_id) REFERENCES roles(id);

ALTER TABLE ONLY auth_providers
    ADD CONSTRAINT auth_providers_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY conversation_participants
    ADD CONSTRAINT conversation_participants_conversation_id_fkey FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE;

ALTER TABLE ONLY conversation_participants
    ADD CONSTRAINT conversation_participants_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY conversations
    ADD CONSTRAINT conversations_entity_id_fkey FOREIGN KEY (entity_id) REFERENCES matches(id) ON DELETE SET NULL;

ALTER TABLE ONLY conversations
    ADD CONSTRAINT conversations_event_id_fkey FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE CASCADE;

ALTER TABLE ONLY conversations
    ADD CONSTRAINT conversations_event_entity1_id_fkey FOREIGN KEY (event_entity1_id) REFERENCES entities(id) ON DELETE SET NULL;

ALTER TABLE ONLY conversations
    ADD CONSTRAINT conversations_event_entity2_id_fkey FOREIGN KEY (event_entity2_id) REFERENCES entities(id) ON DELETE SET NULL;

ALTER TABLE ONLY devices
    ADD CONSTRAINT devices_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY entity_boosts
    ADD CONSTRAINT entity_boosts_entity_id_fkey FOREIGN KEY (entity_id) REFERENCES entities(id);

ALTER TABLE ONLY entity_impressions
    ADD CONSTRAINT entity_impressions_shown_entity_id_fkey FOREIGN KEY (shown_entity_id) REFERENCES entities(id);

ALTER TABLE ONLY entity_impressions
    ADD CONSTRAINT entity_impressions_viewer_entity_id_fkey FOREIGN KEY (viewer_entity_id) REFERENCES entities(id);

ALTER TABLE ONLY entity_unmatches
    ADD CONSTRAINT entity_unmatches_swiper_entity_id_fkey FOREIGN KEY (swiper_entity_id) REFERENCES entities(id);

ALTER TABLE ONLY entity_unmatches
    ADD CONSTRAINT entity_unmatches_target_entity_id_fkey FOREIGN KEY (target_entity_id) REFERENCES entities(id);

ALTER TABLE ONLY event_comments
    ADD CONSTRAINT event_comments_author_user_id_fkey FOREIGN KEY (author_user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_comments
    ADD CONSTRAINT event_comments_deleted_by_admin_id_fkey FOREIGN KEY (deleted_by_admin_id) REFERENCES admins(id) ON DELETE SET NULL;

ALTER TABLE ONLY event_comments
    ADD CONSTRAINT event_comments_deleted_by_user_id_fkey FOREIGN KEY (deleted_by_user_id) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY event_comments
    ADD CONSTRAINT event_comments_event_id_fkey FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_comments
    ADD CONSTRAINT event_comments_parent_id_fkey FOREIGN KEY (parent_id) REFERENCES event_comments(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_comments
    ADD CONSTRAINT event_comments_target_entity_id_fkey FOREIGN KEY (target_entity_id) REFERENCES entities(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_invites
    ADD CONSTRAINT event_invites_event_id_fkey FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_invites
    ADD CONSTRAINT event_invites_invitee_user_id_fkey FOREIGN KEY (invitee_user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_invites
    ADD CONSTRAINT event_invites_inviter_user_id_fkey FOREIGN KEY (inviter_user_id) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY event_join_requests
    ADD CONSTRAINT event_join_requests_event_id_fkey FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_join_requests
    ADD CONSTRAINT event_join_requests_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_join_requests
    ADD CONSTRAINT event_join_requests_decided_by_user_id_fkey FOREIGN KEY (decided_by_user_id) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY event_likes
    ADD CONSTRAINT event_likes_event_id_fkey FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_likes
    ADD CONSTRAINT event_likes_liked_entity_id_fkey FOREIGN KEY (liked_entity_id) REFERENCES entities(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_likes
    ADD CONSTRAINT event_likes_liker_entity_id_fkey FOREIGN KEY (liker_entity_id) REFERENCES entities(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_matches
    ADD CONSTRAINT event_matches_entity1_id_fkey FOREIGN KEY (entity1_id) REFERENCES entities(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_matches
    ADD CONSTRAINT event_matches_entity2_id_fkey FOREIGN KEY (entity2_id) REFERENCES entities(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_matches
    ADD CONSTRAINT event_matches_event_id_fkey FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_organizers
    ADD CONSTRAINT event_organizers_added_by_admin_id_fkey FOREIGN KEY (added_by_admin_id) REFERENCES admins(id) ON DELETE SET NULL;

ALTER TABLE ONLY event_organizers
    ADD CONSTRAINT event_organizers_event_id_fkey FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_organizers
    ADD CONSTRAINT event_organizers_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_participants
    ADD CONSTRAINT event_participants_entity_id_fkey FOREIGN KEY (entity_id) REFERENCES entities(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_participants
    ADD CONSTRAINT event_participants_event_id_fkey FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_participants
    ADD CONSTRAINT event_participants_invite_id_fkey FOREIGN KEY (invite_id) REFERENCES event_invites(id) ON DELETE SET NULL;

ALTER TABLE ONLY event_participants
    ADD CONSTRAINT event_participants_join_request_id_fkey FOREIGN KEY (join_request_id) REFERENCES event_join_requests(id) ON DELETE SET NULL;

ALTER TABLE ONLY event_participants
    ADD CONSTRAINT event_participants_removed_by_admin_id_fkey FOREIGN KEY (removed_by_admin_id) REFERENCES admins(id) ON DELETE SET NULL;

ALTER TABLE ONLY event_participants
    ADD CONSTRAINT event_participants_removed_by_user_id_fkey FOREIGN KEY (removed_by_user_id) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY event_results
    ADD CONSTRAINT event_results_entity_id_fkey FOREIGN KEY (entity_id) REFERENCES entities(id) ON DELETE CASCADE;

ALTER TABLE ONLY event_results
    ADD CONSTRAINT event_results_event_id_fkey FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE CASCADE;

ALTER TABLE ONLY events
    ADD CONSTRAINT events_cover_media_id_fkey FOREIGN KEY (cover_media_id) REFERENCES media(id) ON DELETE SET NULL;

ALTER TABLE ONLY events
    ADD CONSTRAINT events_created_by_admin_id_fkey FOREIGN KEY (created_by_admin_id) REFERENCES admins(id) ON DELETE SET NULL;

ALTER TABLE ONLY group_invites
    ADD CONSTRAINT group_invites_group_id_fkey FOREIGN KEY (group_id) REFERENCES groups(id) ON DELETE CASCADE;

ALTER TABLE ONLY group_invites
    ADD CONSTRAINT group_invites_inviter_id_fkey FOREIGN KEY (inviter_id) REFERENCES users(id);

ALTER TABLE ONLY group_members
    ADD CONSTRAINT group_members_group_id_fkey FOREIGN KEY (group_id) REFERENCES groups(id) ON DELETE CASCADE;

ALTER TABLE ONLY group_members
    ADD CONSTRAINT group_members_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY groups
    ADD CONSTRAINT groups_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id);

ALTER TABLE ONLY groups
    ADD CONSTRAINT groups_entity_id_fkey FOREIGN KEY (entity_id) REFERENCES entities(id);

ALTER TABLE ONLY matches
    ADD CONSTRAINT matches_entity1_id_fkey FOREIGN KEY (entity1_id) REFERENCES entities(id);

ALTER TABLE ONLY matches
    ADD CONSTRAINT matches_entity2_id_fkey FOREIGN KEY (entity2_id) REFERENCES entities(id);

ALTER TABLE ONLY media
    ADD CONSTRAINT media_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY message_reads
    ADD CONSTRAINT message_reads_conversation_id_fkey FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE;

ALTER TABLE ONLY message_reads
    ADD CONSTRAINT message_reads_message_id_fkey FOREIGN KEY (message_id) REFERENCES messages(id) ON DELETE CASCADE;

ALTER TABLE ONLY message_reads
    ADD CONSTRAINT message_reads_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id);

ALTER TABLE ONLY messages
    ADD CONSTRAINT messages_conversation_id_fkey FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE;

ALTER TABLE ONLY messages
    ADD CONSTRAINT messages_media_id_fkey FOREIGN KEY (media_id) REFERENCES media(id) ON DELETE SET NULL;

ALTER TABLE ONLY messages
    ADD CONSTRAINT messages_reply_to_id_fkey FOREIGN KEY (reply_to_id) REFERENCES messages(id) ON DELETE SET NULL;

ALTER TABLE ONLY messages
    ADD CONSTRAINT messages_sender_id_fkey FOREIGN KEY (sender_id) REFERENCES users(id);

ALTER TABLE ONLY photos
    ADD CONSTRAINT photos_media_id_fkey FOREIGN KEY (media_id) REFERENCES media(id);

ALTER TABLE ONLY photos
    ADD CONSTRAINT photos_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY refresh_tokens
    ADD CONSTRAINT refresh_tokens_device_id_fkey FOREIGN KEY (device_id) REFERENCES devices(id) ON DELETE CASCADE;

ALTER TABLE ONLY refresh_tokens
    ADD CONSTRAINT refresh_tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY role_permissions
    ADD CONSTRAINT role_permissions_role_id_fkey FOREIGN KEY (role_id) REFERENCES roles(id) ON DELETE CASCADE;

ALTER TABLE ONLY subscription_plan_features
    ADD CONSTRAINT subscription_plan_features_plan_id_fkey FOREIGN KEY (plan_id) REFERENCES subscription_plans(id) ON DELETE CASCADE;

ALTER TABLE ONLY swipes
    ADD CONSTRAINT swipes_swiped_entity_id_fkey FOREIGN KEY (swiped_entity_id) REFERENCES entities(id);

ALTER TABLE ONLY swipes
    ADD CONSTRAINT swipes_swiper_entity_id_fkey FOREIGN KEY (swiper_entity_id) REFERENCES entities(id);

ALTER TABLE ONLY user_blocks
    ADD CONSTRAINT user_blocks_blocked_entity_id_fkey FOREIGN KEY (blocked_entity_id) REFERENCES entities(id) ON DELETE CASCADE;

ALTER TABLE ONLY user_blocks
    ADD CONSTRAINT user_blocks_blocker_user_id_fkey FOREIGN KEY (blocker_user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY user_consumables
    ADD CONSTRAINT user_consumables_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY user_interested_genders
    ADD CONSTRAINT user_interested_genders_gender_id_fkey FOREIGN KEY (gender_id) REFERENCES master_genders(id) ON DELETE CASCADE;

ALTER TABLE ONLY user_interested_genders
    ADD CONSTRAINT user_interested_genders_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY user_interests
    ADD CONSTRAINT user_interests_interest_id_fkey FOREIGN KEY (interest_id) REFERENCES master_interests(id) ON DELETE CASCADE;

ALTER TABLE ONLY user_interests
    ADD CONSTRAINT user_interests_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY user_languages
    ADD CONSTRAINT user_languages_language_id_fkey FOREIGN KEY (language_id) REFERENCES master_languages(id) ON DELETE CASCADE;

ALTER TABLE ONLY user_languages
    ADD CONSTRAINT user_languages_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY user_notification_settings
    ADD CONSTRAINT user_notification_settings_notification_setting_id_fkey FOREIGN KEY (notification_setting_id) REFERENCES notification_settings(id) ON DELETE CASCADE;

ALTER TABLE ONLY user_notification_settings
    ADD CONSTRAINT user_notification_settings_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY user_reports
    ADD CONSTRAINT user_reports_action_user_id_fkey FOREIGN KEY (action_user_id) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY user_reports
    ADD CONSTRAINT user_reports_conversation_id_fkey FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE SET NULL;

ALTER TABLE ONLY user_reports
    ADD CONSTRAINT user_reports_event_comment_id_fkey FOREIGN KEY (event_comment_id) REFERENCES event_comments(id) ON DELETE SET NULL;

ALTER TABLE ONLY user_reports
    ADD CONSTRAINT user_reports_event_id_fkey FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE SET NULL;

ALTER TABLE ONLY user_reports
    ADD CONSTRAINT user_reports_reporter_user_id_fkey FOREIGN KEY (reporter_user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY user_reports
    ADD CONSTRAINT user_reports_resolved_by_admin_id_fkey FOREIGN KEY (resolved_by_admin_id) REFERENCES admins(id) ON DELETE SET NULL;

ALTER TABLE ONLY user_subscriptions
    ADD CONSTRAINT user_subscriptions_plan_id_fkey FOREIGN KEY (plan_id) REFERENCES subscription_plans(id);

ALTER TABLE ONLY user_subscriptions
    ADD CONSTRAINT user_subscriptions_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY users
    ADD CONSTRAINT users_entity_id_fkey FOREIGN KEY (entity_id) REFERENCES entities(id);

ALTER TABLE ONLY users
    ADD CONSTRAINT users_gender_id_fkey FOREIGN KEY (gender_id) REFERENCES master_genders(id);

ALTER TABLE ONLY users
    ADD CONSTRAINT users_relationship_type_id_fkey FOREIGN KEY (relationship_type_id) REFERENCES master_relationship_types(id);

ALTER TABLE ONLY verification_requests
    ADD CONSTRAINT verification_requests_reviewed_by_fkey FOREIGN KEY (reviewed_by) REFERENCES admins(id) ON DELETE SET NULL;

ALTER TABLE ONLY verification_requests
    ADD CONSTRAINT verification_requests_selfie_deleted_by_fkey FOREIGN KEY (selfie_deleted_by) REFERENCES admins(id) ON DELETE SET NULL;

ALTER TABLE ONLY verification_requests
    ADD CONSTRAINT verification_requests_selfie_media_id_fkey FOREIGN KEY (selfie_media_id) REFERENCES media(id);

ALTER TABLE ONLY verification_requests
    ADD CONSTRAINT verification_requests_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

-- Promotions: what is given (rewards) and on which terms; codes the app
-- user types to claim one; and who claimed what.

CREATE TABLE promotions (
    id uuid NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    starts_at timestamp with time zone,
    ends_at timestamp with time zone,
    is_active boolean DEFAULT true NOT NULL,
    max_total integer,
    max_per_user integer,
    CONSTRAINT promotions_limits_check CHECK (((max_total IS NULL OR max_total > 0) AND (max_per_user IS NULL OR max_per_user > 0))),
    CONSTRAINT promotions_period_check CHECK ((starts_at IS NULL OR ends_at IS NULL OR starts_at < ends_at))
);

ALTER TABLE ONLY promotions
    ADD CONSTRAINT promotions_pkey PRIMARY KEY (id);

CREATE TABLE promotion_rewards (
    id uuid NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    promotion_id uuid NOT NULL,
    kind character varying(20) NOT NULL,
    plan_id uuid,
    days integer,
    item_type character varying(20),
    amount integer,
    CONSTRAINT promotion_rewards_kind_check CHECK ((((kind)::text = 'subscription'::text AND plan_id IS NOT NULL AND days > 0 AND item_type IS NULL AND amount IS NULL) OR ((kind)::text = 'consumable'::text AND plan_id IS NULL AND days IS NULL AND (item_type)::text = ANY ((ARRAY['boost'::character varying, 'crush'::character varying])::text[]) AND amount > 0)))
);

ALTER TABLE ONLY promotion_rewards
    ADD CONSTRAINT promotion_rewards_pkey PRIMARY KEY (id);

ALTER TABLE ONLY promotion_rewards
    ADD CONSTRAINT promotion_rewards_promotion_id_fkey FOREIGN KEY (promotion_id) REFERENCES promotions(id) ON DELETE CASCADE;

ALTER TABLE ONLY promotion_rewards
    ADD CONSTRAINT promotion_rewards_plan_id_fkey FOREIGN KEY (plan_id) REFERENCES subscription_plans(id);

CREATE INDEX idx_promotion_rewards_promotion_id ON promotion_rewards USING btree (promotion_id);

-- Codes are stored upper case; the app's input is normalised the same way.
CREATE TABLE promo_codes (
    id uuid NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    promotion_id uuid NOT NULL,
    code character varying(64) NOT NULL,
    max_redemptions integer,
    is_active boolean DEFAULT true NOT NULL,
    CONSTRAINT promo_codes_code_check CHECK (((code)::text = upper((code)::text) AND length((code)::text) >= 4)),
    CONSTRAINT promo_codes_max_redemptions_check CHECK ((max_redemptions IS NULL OR max_redemptions > 0))
);

ALTER TABLE ONLY promo_codes
    ADD CONSTRAINT promo_codes_pkey PRIMARY KEY (id);

ALTER TABLE ONLY promo_codes
    ADD CONSTRAINT promo_codes_code_key UNIQUE (code);

ALTER TABLE ONLY promo_codes
    ADD CONSTRAINT promo_codes_promotion_id_fkey FOREIGN KEY (promotion_id) REFERENCES promotions(id) ON DELETE CASCADE;

CREATE INDEX idx_promo_codes_promotion_id ON promo_codes USING btree (promotion_id);

CREATE TABLE promotion_redemptions (
    id uuid NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    promotion_id uuid NOT NULL,
    promo_code_id uuid,
    user_id uuid NOT NULL,
    rewards jsonb NOT NULL
);

ALTER TABLE ONLY promotion_redemptions
    ADD CONSTRAINT promotion_redemptions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY promotion_redemptions
    ADD CONSTRAINT promotion_redemptions_promotion_id_fkey FOREIGN KEY (promotion_id) REFERENCES promotions(id) ON DELETE CASCADE;

ALTER TABLE ONLY promotion_redemptions
    ADD CONSTRAINT promotion_redemptions_promo_code_id_fkey FOREIGN KEY (promo_code_id) REFERENCES promo_codes(id) ON DELETE SET NULL;

ALTER TABLE ONLY promotion_redemptions
    ADD CONSTRAINT promotion_redemptions_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

CREATE INDEX idx_promotion_redemptions_promotion_user ON promotion_redemptions USING btree (promotion_id, user_id);

CREATE INDEX idx_promotion_redemptions_promo_code_id ON promotion_redemptions USING btree (promo_code_id);

CREATE INDEX idx_promotion_redemptions_user_id ON promotion_redemptions USING btree (user_id);

ALTER TABLE ONLY user_subscriptions
    ADD CONSTRAINT user_subscriptions_promotion_id_fkey FOREIGN KEY (promotion_id) REFERENCES promotions(id) ON DELETE SET NULL;

-- Announcements: news shown to app users in a popup, and when each user last
-- saw each one (which decides when it is due again).

CREATE TABLE announcements (
    id uuid NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    title character varying(80) NOT NULL,
    body character varying(500) DEFAULT ''::character varying NOT NULL,
    media_id uuid,
    cta_label character varying(30),
    cta_target text,
    starts_at timestamp with time zone,
    ends_at timestamp with time zone,
    frequency character varying(20) DEFAULT 'once'::character varying NOT NULL,
    audience character varying(20) DEFAULT 'all'::character varying NOT NULL,
    priority integer DEFAULT 0 NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    CONSTRAINT announcements_title_check CHECK ((char_length((title)::text) >= 1)),
    CONSTRAINT announcements_cta_check CHECK (((cta_label IS NULL) = (cta_target IS NULL))),
    CONSTRAINT announcements_period_check CHECK ((starts_at IS NULL OR ends_at IS NULL OR starts_at < ends_at)),
    CONSTRAINT announcements_frequency_check CHECK (((frequency)::text = ANY ((ARRAY['once'::character varying, 'daily'::character varying, 'every_open'::character varying])::text[]))),
    CONSTRAINT announcements_audience_check CHECK (((audience)::text = ANY ((ARRAY['all'::character varying, 'free'::character varying, 'premium'::character varying, 'new_users'::character varying])::text[])))
);

ALTER TABLE ONLY announcements
    ADD CONSTRAINT announcements_pkey PRIMARY KEY (id);

ALTER TABLE ONLY announcements
    ADD CONSTRAINT announcements_media_id_fkey FOREIGN KEY (media_id) REFERENCES media(id) ON DELETE SET NULL;

-- The app's query: the active ones, highest priority first, then newest.
CREATE INDEX idx_announcements_active_order ON announcements USING btree (priority DESC, created_at DESC) WHERE is_active;

CREATE INDEX idx_announcements_media_id ON announcements USING btree (media_id);

CREATE TABLE announcement_views (
    announcement_id uuid NOT NULL,
    user_id uuid NOT NULL,
    seen_at timestamp with time zone NOT NULL
);

ALTER TABLE ONLY announcement_views
    ADD CONSTRAINT announcement_views_pkey PRIMARY KEY (announcement_id, user_id);

ALTER TABLE ONLY announcement_views
    ADD CONSTRAINT announcement_views_announcement_id_fkey FOREIGN KEY (announcement_id) REFERENCES announcements(id) ON DELETE CASCADE;

ALTER TABLE ONLY announcement_views
    ADD CONSTRAINT announcement_views_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

CREATE INDEX idx_announcement_views_user_id ON announcement_views USING btree (user_id);

-- Payments: what is sold (products), who takes the money (providers) and by
-- which means (methods), every purchase from every channel, web gateway or app
-- store (orders), and every notification the providers sent (payment_events).

-- A product is how something is sold: days of a plan, or a number of boosts
-- or crushes, at a price. What a plan gives is its features.
CREATE TABLE products (
    id uuid NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    code character varying(64) NOT NULL,
    name text NOT NULL,
    kind character varying(20) NOT NULL,
    plan_id uuid,
    days integer,
    item_type character varying(20),
    amount integer,
    price numeric(14,2) NOT NULL,
    currency character(3) DEFAULT 'IDR'::bpchar NOT NULL,
    apple_product_id character varying(255),
    google_product_id character varying(255),
    is_active boolean DEFAULT true NOT NULL,
    sort_order integer DEFAULT 0 NOT NULL,
    CONSTRAINT products_code_check CHECK (((code)::text ~ '^[a-z0-9_]+$'::text)),
    CONSTRAINT products_kind_check CHECK ((((kind)::text = 'subscription'::text AND plan_id IS NOT NULL AND days > 0 AND item_type IS NULL AND amount IS NULL) OR ((kind)::text = 'consumable'::text AND plan_id IS NULL AND days IS NULL AND (item_type)::text = ANY ((ARRAY['boost'::character varying, 'crush'::character varying])::text[]) AND amount > 0))),
    CONSTRAINT products_price_check CHECK ((price >= (0)::numeric)),
    CONSTRAINT products_currency_check CHECK ((currency ~ '^[A-Z]{3}$'::text))
);

ALTER TABLE ONLY products
    ADD CONSTRAINT products_pkey PRIMARY KEY (id);

ALTER TABLE ONLY products
    ADD CONSTRAINT products_code_key UNIQUE (code);

ALTER TABLE ONLY products
    ADD CONSTRAINT products_apple_product_id_key UNIQUE (apple_product_id);

ALTER TABLE ONLY products
    ADD CONSTRAINT products_google_product_id_key UNIQUE (google_product_id);

ALTER TABLE ONLY products
    ADD CONSTRAINT products_plan_id_fkey FOREIGN KEY (plan_id) REFERENCES subscription_plans(id);

CREATE INDEX idx_products_plan_id ON products USING btree (plan_id);

-- A provider is a company that takes payments: a web gateway the app sends
-- the user to, or an app store (directly or through an aggregator).
CREATE TABLE payment_providers (
    id uuid NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    code character varying(32) NOT NULL,
    name text NOT NULL,
    kind character varying(10) NOT NULL,
    is_active boolean DEFAULT false NOT NULL,
    CONSTRAINT payment_providers_code_check CHECK (((code)::text ~ '^[a-z0-9_]+$'::text)),
    CONSTRAINT payment_providers_kind_check CHECK (((kind)::text = ANY ((ARRAY['gateway'::character varying, 'store'::character varying])::text[])))
);

ALTER TABLE ONLY payment_providers
    ADD CONSTRAINT payment_providers_pkey PRIMARY KEY (id);

ALTER TABLE ONLY payment_providers
    ADD CONSTRAINT payment_providers_code_key UNIQUE (code);

-- A method is how the user pays (QRIS, a bank's virtual account, the App
-- Store...). Several providers may support one; exactly one of them handles
-- it (provider_id), and only one it supports (the foreign key into
-- provider_methods).
CREATE TABLE payment_methods (
    id uuid NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    code character varying(32) NOT NULL,
    name text NOT NULL,
    method_group character varying(10) NOT NULL,
    platforms text[] DEFAULT '{}'::text[] NOT NULL,
    is_active boolean DEFAULT false NOT NULL,
    sort_order integer DEFAULT 0 NOT NULL,
    provider_id uuid,
    icon_media_id uuid,
    CONSTRAINT payment_methods_code_check CHECK (((code)::text ~ '^[a-z0-9_]+$'::text)),
    CONSTRAINT payment_methods_group_check CHECK (((method_group)::text = ANY ((ARRAY['qris'::character varying, 'ewallet'::character varying, 'va'::character varying, 'card'::character varying, 'store'::character varying])::text[]))),
    CONSTRAINT payment_methods_platforms_check CHECK ((platforms <@ ARRAY['web'::text, 'ios'::text, 'android'::text])),
    CONSTRAINT payment_methods_active_check CHECK (((NOT is_active) OR (provider_id IS NOT NULL)))
);

ALTER TABLE ONLY payment_methods
    ADD CONSTRAINT payment_methods_pkey PRIMARY KEY (id);

ALTER TABLE ONLY payment_methods
    ADD CONSTRAINT payment_methods_code_key UNIQUE (code);

-- Which provider supports which method, under what name of its own
-- (provider_channel, e.g. Midtrans' "echannel" for Mandiri), and at what fee.
CREATE TABLE provider_methods (
    provider_id uuid NOT NULL,
    method_id uuid NOT NULL,
    provider_channel text NOT NULL,
    fee_flat numeric(14,2) DEFAULT 0 NOT NULL,
    fee_percent numeric(5,2) DEFAULT 0 NOT NULL,
    CONSTRAINT provider_methods_fee_check CHECK (((fee_flat >= (0)::numeric) AND (fee_percent >= (0)::numeric) AND (fee_percent <= (100)::numeric)))
);

ALTER TABLE ONLY provider_methods
    ADD CONSTRAINT provider_methods_pkey PRIMARY KEY (provider_id, method_id);

ALTER TABLE ONLY provider_methods
    ADD CONSTRAINT provider_methods_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES payment_providers(id) ON DELETE CASCADE;

ALTER TABLE ONLY provider_methods
    ADD CONSTRAINT provider_methods_method_id_fkey FOREIGN KEY (method_id) REFERENCES payment_methods(id) ON DELETE CASCADE;

CREATE INDEX idx_provider_methods_method_id ON provider_methods USING btree (method_id);

ALTER TABLE ONLY payment_methods
    ADD CONSTRAINT payment_methods_provider_fkey FOREIGN KEY (provider_id, id) REFERENCES provider_methods(provider_id, method_id);

ALTER TABLE ONLY payment_methods
    ADD CONSTRAINT payment_methods_icon_media_id_fkey FOREIGN KEY (icon_media_id) REFERENCES media(id) ON DELETE SET NULL;

-- The one ledger of purchases, from every channel, store renewals included.
-- product is what was bought as it was then; the catalog may change.
CREATE TABLE orders (
    id uuid NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    number character varying(32) NOT NULL,
    user_id uuid NOT NULL,
    product_id uuid NOT NULL,
    product jsonb NOT NULL,
    amount numeric(14,2) NOT NULL,
    currency character(3) NOT NULL,
    fee numeric(14,2),
    net numeric(14,2),
    method_id uuid NOT NULL,
    provider_id uuid NOT NULL,
    platform character varying(10) NOT NULL,
    status character varying(10) DEFAULT 'pending'::character varying NOT NULL,
    provider_ref character varying(255),
    checkout jsonb,
    store_original_ref character varying(255),
    is_renewal boolean DEFAULT false NOT NULL,
    environment character varying(10) NOT NULL,
    expires_at timestamp with time zone,
    paid_at timestamp with time zone,
    refunded_at timestamp with time zone,
    failure_reason text,
    credit numeric(14,2) DEFAULT 0 NOT NULL,
    credit_order_id uuid,
    days integer,
    CONSTRAINT orders_credit_check CHECK ((credit >= (0)::numeric)),
    CONSTRAINT orders_days_check CHECK (((days IS NULL) OR (days > 0))),
    CONSTRAINT orders_amount_check CHECK ((amount >= (0)::numeric)),
    CONSTRAINT orders_platform_check CHECK (((platform)::text = ANY ((ARRAY['web'::character varying, 'ios'::character varying, 'android'::character varying])::text[]))),
    CONSTRAINT orders_status_check CHECK (((status)::text = ANY ((ARRAY['pending'::character varying, 'paid'::character varying, 'failed'::character varying, 'expired'::character varying, 'canceled'::character varying, 'refunded'::character varying])::text[]))),
    CONSTRAINT orders_environment_check CHECK (((environment)::text = ANY ((ARRAY['sandbox'::character varying, 'production'::character varying])::text[]))),
    CONSTRAINT orders_paid_check CHECK ((((status)::text <> ALL ((ARRAY['paid'::character varying, 'refunded'::character varying])::text[])) OR (paid_at IS NOT NULL))),
    CONSTRAINT orders_refunded_check CHECK ((((status)::text <> 'refunded'::text) OR (refunded_at IS NOT NULL)))
);

ALTER TABLE ONLY orders
    ADD CONSTRAINT orders_pkey PRIMARY KEY (id);

ALTER TABLE ONLY orders
    ADD CONSTRAINT orders_number_key UNIQUE (number);

ALTER TABLE ONLY orders
    ADD CONSTRAINT orders_provider_ref_key UNIQUE (provider_id, provider_ref);

ALTER TABLE ONLY orders
    ADD CONSTRAINT orders_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id);

ALTER TABLE ONLY orders
    ADD CONSTRAINT orders_credit_order_id_fkey FOREIGN KEY (credit_order_id) REFERENCES orders(id) ON DELETE SET NULL;

ALTER TABLE ONLY orders
    ADD CONSTRAINT orders_product_id_fkey FOREIGN KEY (product_id) REFERENCES products(id);

ALTER TABLE ONLY orders
    ADD CONSTRAINT orders_method_id_fkey FOREIGN KEY (method_id) REFERENCES payment_methods(id);

ALTER TABLE ONLY orders
    ADD CONSTRAINT orders_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES payment_providers(id);

-- An order is paid with a method its provider supports.
ALTER TABLE ONLY orders
    ADD CONSTRAINT orders_provider_method_fkey FOREIGN KEY (provider_id, method_id) REFERENCES provider_methods(provider_id, method_id);

CREATE INDEX idx_orders_created_at ON orders USING btree (created_at);

CREATE INDEX idx_orders_paid_at ON orders USING btree (paid_at);

CREATE INDEX idx_orders_status ON orders USING btree (status);

CREATE INDEX idx_orders_provider_id ON orders USING btree (provider_id);

CREATE INDEX idx_orders_method_id ON orders USING btree (method_id);

CREATE INDEX idx_orders_product_id ON orders USING btree (product_id);

CREATE INDEX idx_orders_user_id ON orders USING btree (user_id, created_at DESC);

CREATE INDEX idx_orders_store_original_ref ON orders USING btree (provider_id, store_original_ref) WHERE (store_original_ref IS NOT NULL);

-- The expiry routine's query.
CREATE INDEX idx_orders_pending_expires_at ON orders USING btree (expires_at) WHERE ((status)::text = 'pending'::text);

-- Every notification a provider sent, as received: a resent one is
-- recognised by its external_id and not applied twice.
CREATE TABLE payment_events (
    id uuid NOT NULL,
    received_at timestamp with time zone NOT NULL,
    provider_id uuid NOT NULL,
    external_id character varying(255) NOT NULL,
    order_id uuid,
    event_type character varying(64) NOT NULL,
    payload jsonb NOT NULL,
    processed_at timestamp with time zone,
    error text
);

ALTER TABLE ONLY payment_events
    ADD CONSTRAINT payment_events_pkey PRIMARY KEY (id);

ALTER TABLE ONLY payment_events
    ADD CONSTRAINT payment_events_external_id_key UNIQUE (provider_id, external_id);

ALTER TABLE ONLY payment_events
    ADD CONSTRAINT payment_events_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES payment_providers(id);

ALTER TABLE ONLY payment_events
    ADD CONSTRAINT payment_events_order_id_fkey FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE SET NULL;

CREATE INDEX idx_payment_events_order_id ON payment_events USING btree (order_id);

CREATE INDEX idx_payment_events_received_at ON payment_events USING btree (received_at);

ALTER TABLE ONLY user_subscriptions
    ADD CONSTRAINT user_subscriptions_order_id_fkey FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE SET NULL;

CREATE INDEX idx_user_subscriptions_order_id ON user_subscriptions USING btree (order_id);

-- Blocking, used by discovery, likes and chats (they read the tables above).

CREATE FUNCTION entity_user_ids(eid uuid) RETURNS TABLE(user_id uuid)
    LANGUAGE sql STABLE PARALLEL SAFE
    AS $$
    SELECT u.id FROM users u WHERE u.entity_id = eid
    UNION
    SELECT gm.user_id FROM groups g JOIN group_members gm ON gm.group_id = g.id WHERE g.entity_id = eid
$$;

CREATE FUNCTION blocked_entity_ids(p uuid) RETURNS TABLE(entity_id uuid)
    LANGUAGE sql STABLE PARALLEL SAFE
    AS $$
    WITH mine AS (
        -- The users behind p.
        SELECT user_id FROM entity_user_ids(p)
    ), my_entities AS (
        -- p, and the own entity of each user behind it.
        SELECT p AS id
        UNION
        SELECT u.entity_id FROM users u JOIN mine ON u.id = mine.user_id
    ), blocked_by_us AS (
        SELECT b.blocked_entity_id AS id
        FROM user_blocks b JOIN mine ON b.blocker_user_id = mine.user_id
    ), hidden_users AS (
        -- Users we blocked, and users who blocked us.
        SELECT u.id FROM users u JOIN blocked_by_us bu ON u.entity_id = bu.id
        UNION
        SELECT b.blocker_user_id FROM user_blocks b JOIN my_entities me ON b.blocked_entity_id = me.id
    )
    SELECT id FROM blocked_by_us
    UNION
    SELECT u.entity_id FROM users u JOIN hidden_users h ON u.id = h.id
    UNION
    SELECT g.entity_id
    FROM group_members gm JOIN groups g ON g.id = gm.group_id JOIN hidden_users h ON gm.user_id = h.id
$$;

CREATE FUNCTION entities_blocked(p uuid, q uuid) RETURNS boolean
    LANGUAGE sql STABLE PARALLEL SAFE
    AS $$
    SELECT EXISTS (SELECT 1 FROM blocked_entity_ids(p) b WHERE b.entity_id = q)
$$;
