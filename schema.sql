CREATE TABLE IF NOT EXISTS workflows(name text PRIMARY KEY, spec jsonb NOT NULL);
CREATE TABLE IF NOT EXISTS accounts(name text PRIMARY KEY, role text NOT NULL CHECK(role IN ('viewer','operator','admin')), digest bytea UNIQUE NOT NULL);
CREATE TABLE IF NOT EXISTS usage_daily(day date NOT NULL, provider text NOT NULL, calls bigint NOT NULL, failures bigint NOT NULL, input bigint NOT NULL, output bigint NOT NULL, usd numeric NOT NULL, PRIMARY KEY(day,provider));
