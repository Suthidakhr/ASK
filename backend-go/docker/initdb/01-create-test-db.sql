-- Runs once, on the first start of an empty ask-pgdata volume (docker-entrypoint-initdb.d).
-- ask_test is the database `make test-integration` uses; integration tests reset its tables.
CREATE DATABASE ask_test OWNER ask;
