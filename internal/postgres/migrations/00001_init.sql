-- +goose Up
-- The commerce schema holds canonical domain tables, which arrive with
-- V1C-138. This first migration proves the migration path end to end.
CREATE SCHEMA IF NOT EXISTS commerce;

-- +goose Down
DROP SCHEMA IF EXISTS commerce;
