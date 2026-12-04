-- Splits: a program has days, a day has exercises. Every query reaches rows through programs.user_id, so a valid
-- id belonging to someone else is indistinguishable from a missing one. Deletes are soft; reads filter the program,
-- the day and the exercise.

-- name: ListPrograms :many
select p.id, p.name, p.description, p.updated_at,
       exists (select 1 from program_enrollments e where e.program_id = p.id and e.ended_at is null) as active,
       (select count(*) from program_days d where d.program_id = p.id and d.deleted_at is null)::bigint as day_count,
       (select count(*) from program_day_exercises x
          join program_days d on d.id = x.program_day_id and d.deleted_at is null
         where d.program_id = p.id and x.deleted_at is null)::bigint as exercise_count
  from programs p
 where p.user_id = @user_id and p.deleted_at is null and not p.is_template
 order by p.updated_at desc, p.id;

-- name: CountPrograms :one
select count(*) from programs where user_id = @user_id and deleted_at is null and not is_template;

-- name: InsertProgram :one
insert into programs (user_id, name, description) values (@user_id, @name, @description) returning id;

-- name: GetProgram :one
select id, name, description, is_template, created_at, updated_at from programs
 where id = @id and user_id = @user_id and deleted_at is null;

-- name: LockProgram :one
-- Held until the transaction ends, so concurrent edits of one split are applied one after the other.
select id from programs where id = @id and user_id = @user_id and deleted_at is null for update;

-- name: UpdateProgram :execrows
update programs
   set name = coalesce(sqlc.narg('name')::text, name),
       description = coalesce(sqlc.narg('description')::text, description)
 where id = @id and user_id = @user_id and deleted_at is null;

-- name: DeleteProgram :execrows
update programs set deleted_at = now() where id = @id and user_id = @user_id and deleted_at is null;

-- name: ListProgramDays :many
select id, name, position from program_days
 where program_id = @program_id and deleted_at is null
 order by position, id;

-- name: ListProgramDayExercises :many
select x.id, x.program_day_id, x.exercise_id, e.name as exercise_name, e.slug as exercise_slug, effective_kind(e.id, x.variant_key)::text as kind, x.position,
       x.variant_key, x.target_sets, x.rep_min, x.rep_max, x.notes
  from program_day_exercises x
  join program_days d on d.id = x.program_day_id and d.deleted_at is null
  join exercises e on e.id = x.exercise_id
 where d.program_id = @program_id and x.deleted_at is null
 order by d.position, d.id, x.position, x.id;

-- name: ListProgramDayTags :many
select t.program_day_exercise_id, v.id as tag_id, v.slug, v.name, v.category::text as category
  from program_day_exercise_tags t
  join variation_tags v on v.id = t.tag_id
  join program_day_exercises x on x.id = t.program_day_exercise_id and x.deleted_at is null
  join program_days d on d.id = x.program_day_id and d.deleted_at is null
 where d.program_id = @program_id
 order by t.program_day_exercise_id, v.category, v.name;

-- name: CountProgramDays :one
select count(*) from program_days where program_id = @program_id and deleted_at is null;

-- name: NextProgramDayPosition :one
select (coalesce(max(position), 0) + 1)::int4 as next_position from program_days
 where program_id = @program_id and deleted_at is null;

-- name: InsertProgramDay :one
insert into program_days (program_id, name, position) values (@program_id, @name, @position) returning id;

-- name: ProgramOfDay :one
-- The split a day belongs to, when it is the caller's.
select d.program_id from program_days d
  join programs p on p.id = d.program_id and p.user_id = @user_id and p.deleted_at is null
 where d.id = @id and d.deleted_at is null;

-- name: RenameProgramDay :execrows
update program_days set name = @name where id = @id and deleted_at is null;

-- name: DeleteProgramDay :execrows
update program_days set deleted_at = now() where id = @id and deleted_at is null;

-- name: DeleteProgramDayExercises :exec
update program_day_exercises set deleted_at = now() where program_day_id = @program_day_id and deleted_at is null;

-- name: CountProgramDayExercises :one
select count(*) from program_day_exercises where program_day_id = @program_day_id and deleted_at is null;

-- name: NextProgramDayExercisePosition :one
select (coalesce(max(position), 0) + 1)::int4 as next_position from program_day_exercises
 where program_day_id = @program_day_id and deleted_at is null;

-- name: InsertProgramDayExercise :one
insert into program_day_exercises (program_day_id, exercise_id, position, target_sets, rep_min, rep_max, notes)
values (@program_day_id, @exercise_id, @position, @target_sets, @rep_min, @rep_max, @notes)
returning id;

-- name: InsertProgramDayExerciseTags :exec
-- The tag trigger recomputes variant_key for each inserted row.
insert into program_day_exercise_tags (program_day_exercise_id, tag_id)
select @program_day_exercise_id, unnest(@tag_ids::uuid[]) on conflict do nothing;

-- name: ProgramOfDayExercise :one
-- The split an exercise belongs to, when it is the caller's.
select d.program_id from program_day_exercises x
  join program_days d on d.id = x.program_day_id and d.deleted_at is null
  join programs p on p.id = d.program_id and p.user_id = @user_id and p.deleted_at is null
 where x.id = @id and x.deleted_at is null;

-- name: SetProgramDayExerciseTargets :exec
update program_day_exercises
   set target_sets = @target_sets, rep_min = @rep_min, rep_max = @rep_max, notes = @notes
 where id = @id and deleted_at is null;

-- name: DeleteProgramDayExercise :exec
update program_day_exercises set deleted_at = now() where id = @id and deleted_at is null;

-- name: SetProgramDayPositions :exec
-- Positions follow the order of the ids.
update program_days d set position = v.pos::int4
  from (select unnest(@ids::uuid[]) as id, generate_subscripts(@ids::uuid[], 1) as pos) v
 where d.id = v.id and d.program_id = @program_id and d.deleted_at is null;

-- name: SetProgramExercisePlacements :exec
-- Puts each exercise on its day at its place; the three arrays line up by index.
update program_day_exercises x set program_day_id = v.day_id, position = v.pos
  from (select unnest(@ids::uuid[]) as id, unnest(@day_ids::uuid[]) as day_id, unnest(@positions::int4[]) as pos) v
 where x.id = v.id and x.deleted_at is null;

-- name: ActiveProgramID :one
-- The split the caller is following, if it still exists.
select e.program_id from program_enrollments e
  join programs p on p.id = e.program_id and p.deleted_at is null
 where e.user_id = @user_id and e.ended_at is null;

-- name: EndUserEnrollments :exec
update program_enrollments set ended_at = now() where user_id = @user_id and ended_at is null;

-- name: InsertEnrollment :exec
insert into program_enrollments (user_id, program_id) values (@user_id, @program_id);

-- name: EndProgramEnrollments :exec
update program_enrollments set ended_at = now() where program_id = @program_id and ended_at is null;

-- name: LastDoneByDay :many
-- When each day of a split was last started as a workout.
select w.program_day_id::uuid as program_day_id, max(w.started_at)::timestamptz as last_done_at
  from workouts w
  join program_days d on d.id = w.program_day_id and d.program_id = @program_id and d.deleted_at is null
 where w.user_id = @user_id and w.deleted_at is null
 group by w.program_day_id;

-- name: GetTemplate :one
-- A template is readable by everyone.
select id, name, description, is_template, created_at, updated_at from programs
 where id = @id and is_template and deleted_at is null;

-- name: ListTemplates :many
select p.id, p.name, p.description, (p.user_id = @user_id)::bool as mine,
       (select count(*) from program_days d where d.program_id = p.id and d.deleted_at is null)::bigint as day_count,
       (select count(*) from program_day_exercises x
          join program_days d on d.id = x.program_day_id and d.deleted_at is null
         where d.program_id = p.id and x.deleted_at is null)::bigint as exercise_count
  from programs p
 where p.is_template and p.deleted_at is null
 order by p.created_at, p.id;

-- name: InsertTemplate :one
insert into programs (user_id, name, description, is_template) values (@user_id, @name, @description, true) returning id;

-- name: InsertProgramCopy :one
insert into programs (user_id, name, description, forked_from_id) values (@user_id, @name, @description, @forked_from_id) returning id;

-- name: ProgramIsTemplate :one
select is_template from programs where id = @id and deleted_at is null;

-- name: ProgramUserRole :one
select role from users where id = @id and deleted_at is null;

-- name: ResolveOfficialExercise :one
-- Follows a merge pointer, for exercises everyone can see: what a template may hold.
select coalesce(merged_into_id, id)::uuid as exercise_id from exercises
 where id = @id and deleted_at is null and status = 'official';

-- name: OfficialExerciseBySlug :one
-- A catalog exercise by its stable slug, following a merge pointer: how a split file names exercises.
select coalesce(merged_into_id, id)::uuid as exercise_id from exercises
 where slug = @slug and status = 'official' and deleted_at is null;

-- name: TagsBySlugs :many
select id, slug from variation_tags where slug = any(@slugs::text[]);
