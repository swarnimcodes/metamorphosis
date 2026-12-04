-- +goose Up
-- A variation can change what a set records. Back Extension is bodyweight (+ added weight) on the bench, but on the
-- seated machine the weight is the stack. The override is per exercise, not per tag: "machine" does not mean a
-- weight-stack load on every bodyweight exercise (an assisted dip machine is a counterweight).
alter table exercise_variation_tags add column kind exercise_kind;
comment on column exercise_variation_tags.kind is
    'When set, an entry of this exercise with this tag logs as this kind instead of the exercise''s own. Null keeps the exercise''s kind.';

-- The kind an entry of an exercise in a variant (sorted tag slugs joined by "+") logs as: the first overriding tag by
-- slug, else the exercise's own kind. Readers use this wherever an entry or a variant reports its kind.
-- +goose StatementBegin
create function effective_kind(exercise uuid, variant_key text) returns exercise_kind
language sql stable as $$
    select coalesce(
        (select evt.kind
           from exercise_variation_tags evt
           join variation_tags t on t.id = evt.tag_id
          where evt.exercise_id = exercise
            and evt.kind is not null
            and t.slug = any (string_to_array(variant_key, '+'))
          order by t.slug
          limit 1),
        (select e.kind from exercises e where e.id = exercise));
$$;
-- +goose StatementEnd

-- +goose Down
drop function effective_kind(uuid, text);
alter table exercise_variation_tags drop column kind;
