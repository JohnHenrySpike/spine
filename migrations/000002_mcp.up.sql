create table api_key (
    id           text        primary key default gen_random_uuid(),
    usr_id       bigint      not null references usr (id) on delete cascade,
    name         text        not null default '',
    key_hash     text        not null,
    key_prefix   text        not null default '',
    created_at   timestamptz not null default now(),
    last_used_at timestamptz
);

create unique index idx_api_key_key_hash on api_key (key_hash);
create index idx_api_key_usr_id on api_key (usr_id);

create table oauth_grant (
    id             text        primary key default gen_random_uuid(),
    usr_id         bigint      not null references usr (id) on delete cascade,
    client_id      text        not null,
    client_name    text        not null default '',
    redirect_uri   text        not null default '',
    code_challenge text        not null default '',
    created_at     timestamptz not null default now(),
    connected_at   timestamptz,
    last_used_at   timestamptz
);

create index idx_oauth_grant_usr_id on oauth_grant (usr_id);

create table oauth_token (
    token_hash text        primary key,
    grant_id   text        not null references oauth_grant (id) on delete cascade,
    kind       text        not null,
    expires_at timestamptz not null,
    created_at timestamptz not null default now()
);

create index idx_oauth_token_grant_id on oauth_token (grant_id);
create index idx_oauth_token_expires_at on oauth_token (expires_at);
