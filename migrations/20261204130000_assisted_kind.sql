-- +goose Up
-- Assisted exercises (a counterweight machine or a band) record the assistance: less is stronger, and it is not
-- weight lifted. A value of its own because Postgres cannot use a new enum value in the transaction that adds it.
alter type exercise_kind add value 'assisted_reps';

-- +goose Down
select 1;
