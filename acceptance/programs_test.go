package acceptance

import (
	"strings"
	"testing"
)

func newProgram(t *testing.T, token, name string) Val {
	t.Helper()
	return created(t, post(t, "/programs", token, map[string]any{"name": name})).JSON
}

func addDay(t *testing.T, token, programID, name string) Val {
	t.Helper()
	return created(t, post(t, "/programs/"+programID+"/days", token, map[string]any{"name": name})).JSON
}

func addPlanned(t *testing.T, token, dayID string, body map[string]any) Val {
	t.Helper()
	return created(t, post(t, "/program-days/"+dayID+"/exercises", token, body)).JSON
}

// dayNamed finds a day of a program by name.
func dayNamed(t *testing.T, p Val, name string) Val {
	t.Helper()
	for _, d := range p.Get("days").Arr() {
		if d.Get("name").Str() == name {
			return d
		}
	}
	t.Fatalf("no day %q in %s", name, p)
	return Val{}
}

func exerciseNames(day Val) []string { return strs(day.Get("exercises"), "exercise_name") }

func TestProgramLifecycleAndShape(t *testing.T) {
	t.Parallel()
	u := newUser(t, "splitter")
	unauthorized(t, get(t, "/programs", ""))
	emptyArray(t, "no splits yet", ok(t, get(t, "/programs", u.Token)).JSON)

	p := created(t, post(t, "/programs", u.Token, map[string]any{"name": "  Push Pull Legs  ", "description": "Six days"})).JSON
	eq(t, "field count", p.Len(), 7)
	isTrue(t, "an own split is not a template", !p.Get("is_template").Bool())
	isTrue(t, "id is a uuid", uuidish(p.Get("id").Str()))
	str(t, "name trimmed", p.Get("name"), "Push Pull Legs")
	str(t, "description", p.Get("description"), "Six days")
	emptyArray(t, "days", p.Get("days"))
	id := p.Get("id").Str()

	list := ok(t, get(t, "/programs", u.Token)).JSON
	arrayLen(t, "one split", list, 1)
	eq(t, "summary field count", list.Idx(0).Len(), 7)
	isTrue(t, "not active yet", !list.Idx(0).Get("active").Bool())
	num(t, "day_count", list.Idx(0).Get("day_count"), 0)
	num(t, "exercise_count", list.Idx(0).Get("exercise_count"), 0)

	// Validation.
	status(t, post(t, "/programs", u.Token, map[string]any{"name": "   "}), 400)
	status(t, post(t, "/programs", u.Token, map[string]any{}), 400)
	status(t, post(t, "/programs", u.Token, map[string]any{"name": randLetters(61)}), 400)
	status(t, patch(t, "/programs/"+id, u.Token, map[string]any{"name": ""}), 400)

	// Rename; an omitted description stays.
	r := ok(t, patch(t, "/programs/"+id, u.Token, map[string]any{"name": "PPL"})).JSON
	str(t, "renamed", r.Get("name"), "PPL")
	str(t, "description kept", r.Get("description"), "Six days")

	noContent(t, del(t, "/programs/"+id, u.Token))
	notFound(t, get(t, "/programs/"+id, u.Token))
	notFound(t, del(t, "/programs/"+id, u.Token))
	emptyArray(t, "deleted split is gone from the list", ok(t, get(t, "/programs", u.Token)).JSON)
}

func TestProgramDaysAndPlannedExercises(t *testing.T) {
	t.Parallel()
	u := newUser(t, "planner")
	bench := exerciseBySlug(t, u.Token, "bench-press")
	curl := exerciseBySlug(t, u.Token, "bicep-curl")
	barbell, incline := tagBySlug(t, u.Token, "barbell"), tagBySlug(t, u.Token, "incline")

	p := newProgram(t, u.Token, "Upper Lower")
	id := p.Get("id").Str()
	p = addDay(t, u.Token, id, "  Upper ")
	eq(t, "day field count", p.Get("days").Idx(0).Len(), 4)
	str(t, "day name trimmed", p.Get("days").Idx(0).Get("name"), "Upper")
	num(t, "first day position", p.Get("days").Idx(0).Get("position"), 1)
	p = addDay(t, u.Token, id, "Lower")
	num(t, "second day position", p.Get("days").Idx(1).Get("position"), 2)
	upper := dayNamed(t, p, "Upper").Get("id").Str()
	status(t, post(t, "/programs/"+id+"/days", u.Token, map[string]any{"name": " "}), 400)

	// An exercise with variations and targets; the variant key follows the tags.
	p = addPlanned(t, u.Token, upper, map[string]any{
		"exercise_id": bench, "tag_ids": []string{barbell, incline}, "target_sets": 4, "rep_min": 5, "rep_max": 8, "notes": "pause on the chest",
	})
	ex := dayNamed(t, p, "Upper").Get("exercises").Idx(0)
	eq(t, "exercise field count", ex.Len(), 11)
	str(t, "name", ex.Get("exercise_name"), "Bench Press")
	str(t, "variant key", ex.Get("variant_key"), "barbell+incline")
	arrayLen(t, "tags", ex.Get("tags"), 2)
	eq(t, "tag field count", ex.Get("tags").Idx(0).Len(), 4)
	num(t, "target sets", ex.Get("target_sets"), 4)
	num(t, "rep min", ex.Get("rep_min"), 5)
	num(t, "rep max", ex.Get("rep_max"), 8)
	str(t, "notes", ex.Get("notes"), "pause on the chest")
	num(t, "position", ex.Get("position"), 1)

	// Bare exercise: targets are null, tags an empty array.
	p = addPlanned(t, u.Token, upper, map[string]any{"exercise_id": curl})
	bare := dayNamed(t, p, "Upper").Get("exercises").Idx(1)
	null(t, "target_sets", bare.Get("target_sets"))
	null(t, "rep_min", bare.Get("rep_min"))
	null(t, "notes", bare.Get("notes"))
	emptyArray(t, "tags", bare.Get("tags"))
	str(t, "untagged variant", bare.Get("variant_key"), "")
	num(t, "second position", bare.Get("position"), 2)

	// A merged exercise resolves to the one it was merged into: no one can plan a retired exercise.
	hammer := sql(t, "select id from exercises where slug = 'hammer-curl'")
	p = addPlanned(t, u.Token, upper, map[string]any{"exercise_id": hammer})
	str(t, "merged exercise resolves", dayNamed(t, p, "Upper").Get("exercises").Idx(2).Get("exercise_name"), "Bicep Curl")

	// Bad input.
	status(t, post(t, "/program-days/"+upper+"/exercises", u.Token, map[string]any{}), 400)
	errBody(t, post(t, "/program-days/"+upper+"/exercises", u.Token, map[string]any{"exercise_id": newUUID()}), 400, "unknown exercise", "")
	for _, bad := range []map[string]any{
		{"target_sets": 0}, {"target_sets": 21}, {"rep_min": 0}, {"rep_max": 101}, {"rep_min": 9, "rep_max": 8},
	} {
		bad["exercise_id"] = bench
		status(t, post(t, "/program-days/"+upper+"/exercises", u.Token, bad), 400)
	}

	// Targets are replaced as a whole: a field left out is cleared.
	exID := ex.Get("id").Str()
	p = ok(t, put(t, "/program-exercises/"+exID, u.Token, map[string]any{"target_sets": 3, "rep_min": 8, "rep_max": 12})).JSON
	ex = dayNamed(t, p, "Upper").Get("exercises").Idx(0)
	num(t, "new sets", ex.Get("target_sets"), 3)
	num(t, "new rep min", ex.Get("rep_min"), 8)
	null(t, "notes cleared", ex.Get("notes"))
	str(t, "tags untouched", ex.Get("variant_key"), "barbell+incline")
	p = ok(t, put(t, "/program-exercises/"+exID, u.Token, map[string]any{})).JSON
	null(t, "all cleared", dayNamed(t, p, "Upper").Get("exercises").Idx(0).Get("target_sets"))
	status(t, put(t, "/program-exercises/"+exID, u.Token, map[string]any{"rep_min": 12, "rep_max": 8}), 400)

	// Rename and delete.
	p = ok(t, patch(t, "/program-days/"+upper, u.Token, map[string]any{"name": "Upper A"})).JSON
	upperA := dayNamed(t, p, "Upper A")
	p = ok(t, del(t, "/program-exercises/"+exID, u.Token)).JSON
	eq(t, "exercises left", len(exerciseNames(dayNamed(t, p, "Upper A"))), 2)
	list := ok(t, get(t, "/programs", u.Token)).JSON
	num(t, "exercise_count", list.Idx(0).Get("exercise_count"), 2)
	num(t, "day_count", list.Idx(0).Get("day_count"), 2)

	p = ok(t, del(t, "/program-days/"+upperA.Get("id").Str(), u.Token)).JSON
	arrayLen(t, "days left", p.Get("days"), 1)
	str(t, "Lower remains", p.Get("days").Idx(0).Get("name"), "Lower")
	list = ok(t, get(t, "/programs", u.Token)).JSON
	num(t, "a deleted day takes its exercises out of the count", list.Idx(0).Get("exercise_count"), 0)
}

func layoutBody(days ...map[string]any) map[string]any {
	return map[string]any{"days": days}
}

func dayLayout(id string, exerciseIDs ...string) map[string]any {
	if exerciseIDs == nil {
		exerciseIDs = []string{}
	}
	return map[string]any{"id": id, "exercise_ids": exerciseIDs}
}

func TestProgramLayoutReordersAndMoves(t *testing.T) {
	t.Parallel()
	u := newUser(t, "arranger")
	slugs := []string{"bench-press", "squat", "deadlift", "bicep-curl"}
	p := newProgram(t, u.Token, "Arrange")
	id := p.Get("id").Str()
	addDay(t, u.Token, id, "A")
	addDay(t, u.Token, id, "B")
	p = addDay(t, u.Token, id, "C")
	a, b, c := dayNamed(t, p, "A").Get("id").Str(), dayNamed(t, p, "B").Get("id").Str(), dayNamed(t, p, "C").Get("id").Str()
	for _, slug := range slugs[:3] {
		addPlanned(t, u.Token, a, map[string]any{"exercise_id": exerciseBySlug(t, u.Token, slug)})
	}
	p = addPlanned(t, u.Token, b, map[string]any{"exercise_id": exerciseBySlug(t, u.Token, slugs[3])})
	ids := func(day string) []string { return strs(dayNamed(t, p, day).Get("exercises"), "id") }
	bench, squat, dead := ids("A")[0], ids("A")[1], ids("A")[2]
	curl := ids("B")[0]

	// Reorder inside a day, move one to another day, and reorder the days, in one write.
	p = ok(t, put(t, "/programs/"+id+"/layout", u.Token, layoutBody(
		dayLayout(c, squat),
		dayLayout(a, dead, bench),
		dayLayout(b, curl),
	))).JSON
	sameStrings(t, "day order", strs(p.Get("days"), "name"), []string{"C", "A", "B"})
	sameStrings(t, "C holds the moved exercise", exerciseNames(dayNamed(t, p, "C")), []string{"Squat"})
	sameStrings(t, "A is reordered", exerciseNames(dayNamed(t, p, "A")), []string{"Deadlift", "Bench Press"})
	sameStrings(t, "persisted", exerciseNames(dayNamed(t, ok(t, get(t, "/programs/"+id, u.Token)).JSON, "A")), []string{"Deadlift", "Bench Press"})
	num(t, "positions restart on every day", dayNamed(t, p, "A").Get("exercises").Idx(1).Get("position"), 2)
	num(t, "day position", dayNamed(t, p, "C").Get("position"), 1)
	// The moved exercise keeps its id.
	str(t, "moved exercise id", dayNamed(t, p, "C").Get("exercises").Idx(0).Get("id"), squat)

	// A day can be emptied.
	p = ok(t, put(t, "/programs/"+id+"/layout", u.Token, layoutBody(dayLayout(c), dayLayout(a, dead, bench, squat), dayLayout(b, curl)))).JSON
	emptyArray(t, "emptied day", dayNamed(t, p, "C").Get("exercises"))

	// Anything that is not exactly the current set is a stale copy: 409, nothing changes.
	before := ok(t, get(t, "/programs/"+id, u.Token)).JSON.String()
	stale := func(why string, body map[string]any) {
		t.Helper()
		errBody(t, put(t, "/programs/"+id+"/layout", u.Token, body), 409, "this split changed somewhere else: reload it and try again", "layout_stale")
		eq(t, why+": unchanged", ok(t, get(t, "/programs/"+id, u.Token)).JSON.String(), before)
	}
	stale("an exercise left out", layoutBody(dayLayout(c), dayLayout(a, dead, bench), dayLayout(b, curl)))
	stale("a day left out", layoutBody(dayLayout(a, dead, bench, squat), dayLayout(b, curl)))
	stale("an exercise twice", layoutBody(dayLayout(c, bench), dayLayout(a, dead, bench, squat), dayLayout(b, curl)))
	stale("a day twice", layoutBody(dayLayout(c), dayLayout(c), dayLayout(b, curl, dead, bench, squat)))
	stale("an unknown exercise", layoutBody(dayLayout(c, newUUID()), dayLayout(a, dead, bench, squat), dayLayout(b, curl)))
	stale("an unknown day", layoutBody(dayLayout(newUUID()), dayLayout(a, dead, bench, squat), dayLayout(b, curl)))

	// An exercise that was deleted elsewhere makes an old layout stale; the new one works.
	p = ok(t, del(t, "/program-exercises/"+curl, u.Token)).JSON
	errBody(t, put(t, "/programs/"+id+"/layout", u.Token, layoutBody(dayLayout(c), dayLayout(a, dead, bench, squat), dayLayout(b, curl))), 409,
		"this split changed somewhere else: reload it and try again", "layout_stale")
	ok(t, put(t, "/programs/"+id+"/layout", u.Token, layoutBody(dayLayout(c), dayLayout(a, dead, bench, squat), dayLayout(b))))

	status(t, put(t, "/programs/"+id+"/layout", u.Token, map[string]any{}), 400)
}

func TestProgramsArePrivate(t *testing.T) {
	t.Parallel()
	owner, other := newUser(t, "owner"), newUser(t, "snoop")
	bench := exerciseBySlug(t, owner.Token, "bench-press")
	p := newProgram(t, owner.Token, "Mine")
	id := p.Get("id").Str()
	p = addDay(t, owner.Token, id, "Day")
	day := p.Get("days").Idx(0).Get("id").Str()
	p = addPlanned(t, owner.Token, day, map[string]any{"exercise_id": bench})
	ex := p.Get("days").Idx(0).Get("exercises").Idx(0).Get("id").Str()

	emptyArray(t, "list", ok(t, get(t, "/programs", other.Token)).JSON)
	notFound(t, get(t, "/programs/"+id, other.Token))
	notFound(t, patch(t, "/programs/"+id, other.Token, map[string]any{"name": "Taken"}))
	notFound(t, del(t, "/programs/"+id, other.Token))
	notFound(t, post(t, "/programs/"+id+"/days", other.Token, map[string]any{"name": "X"}))
	notFound(t, put(t, "/programs/"+id+"/layout", other.Token, layoutBody(dayLayout(day, ex))))
	notFound(t, patch(t, "/program-days/"+day, other.Token, map[string]any{"name": "X"}))
	notFound(t, del(t, "/program-days/"+day, other.Token))
	notFound(t, post(t, "/program-days/"+day+"/exercises", other.Token, map[string]any{"exercise_id": bench}))
	notFound(t, put(t, "/program-exercises/"+ex, other.Token, map[string]any{"target_sets": 1}))
	notFound(t, del(t, "/program-exercises/"+ex, other.Token))

	// Nothing changed for the owner.
	again := ok(t, get(t, "/programs/"+id, owner.Token)).JSON
	str(t, "name", again.Get("name"), "Mine")
	arrayLen(t, "days", again.Get("days"), 1)
	arrayLen(t, "exercises", again.Get("days").Idx(0).Get("exercises"), 1)

	// Another person's private exercise cannot be planned either.
	requireDB(t)
	private := sql(t, "insert into exercises (name, kind, status, created_by) values ('Mine "+randLetters(8)+"', 'weight_reps', 'user', '"+owner.ID+"') returning id")
	ownerDay := addDay(t, other.Token, newProgram(t, other.Token, "Theirs").Get("id").Str(), "D")
	errBody(t, post(t, "/program-days/"+ownerDay.Get("days").Idx(0).Get("id").Str()+"/exercises", other.Token, map[string]any{"exercise_id": private}), 400, "unknown exercise", "")
}

func TestProgramLimits(t *testing.T) {
	t.Parallel()
	u := newUser(t, "limits")
	bench := exerciseBySlug(t, u.Token, "bench-press")
	p := newProgram(t, u.Token, "Big")
	id := p.Get("id").Str()
	for i := 0; i < 14; i++ {
		p = addDay(t, u.Token, id, "Day")
	}
	errBody(t, post(t, "/programs/"+id+"/days", u.Token, map[string]any{"name": "One more"}), 409, "a split can have at most 14 days", "too_many_days")
	day := p.Get("days").Idx(0).Get("id").Str()
	for i := 0; i < 30; i++ {
		addPlanned(t, u.Token, day, map[string]any{"exercise_id": bench})
	}
	errBody(t, post(t, "/program-days/"+day+"/exercises", u.Token, map[string]any{"exercise_id": bench}), 409, "a day can have at most 30 exercises", "too_many_exercises")

	for i := 1; i < 20; i++ {
		newProgram(t, u.Token, "Split")
	}
	errBody(t, post(t, "/programs", u.Token, map[string]any{"name": "Twenty one"}), 409, "you have as many splits as you can keep: delete one first", "too_many_programs")
	noContent(t, del(t, "/programs/"+id, u.Token))
	newProgram(t, u.Token, "Room again")
}

// plannedDay makes a split with one day holding the given exercises, and returns the program and the day id.
func plannedDay(t *testing.T, u User, name string, slugs ...string) (string, string) {
	t.Helper()
	p := newProgram(t, u.Token, name)
	id := p.Get("id").Str()
	p = addDay(t, u.Token, id, "Day")
	day := p.Get("days").Idx(0).Get("id").Str()
	for _, slug := range slugs {
		addPlanned(t, u.Token, day, map[string]any{"exercise_id": exerciseBySlug(t, u.Token, slug)})
	}
	return id, day
}

func TestFollowingASplit(t *testing.T) {
	t.Parallel()
	u := newUser(t, "follower")
	notFound(t, get(t, "/active-program", u.Token))
	unauthorized(t, get(t, "/active-program", ""))

	a, _ := plannedDay(t, u, "A", "squat")
	b, _ := plannedDay(t, u, "B", "bench-press")
	status(t, put(t, "/programs/"+a+"/active", u.Token, nil), 204)
	plan := ok(t, get(t, "/active-program", u.Token)).JSON
	eq(t, "field count", plan.Len(), 3)
	str(t, "following A", plan.Get("program").Get("name"), "A")
	arrayLen(t, "days", plan.Get("days"), 1)
	eq(t, "day field count", plan.Get("days").Idx(0).Len(), 2)
	null(t, "never done", plan.Get("days").Idx(0).Get("last_done_at"))

	// One split is followed at a time.
	status(t, put(t, "/programs/"+b+"/active", u.Token, nil), 204)
	str(t, "now following B", ok(t, get(t, "/active-program", u.Token)).Get("program").Get("name"), "B")
	list := ok(t, get(t, "/programs", u.Token)).JSON
	active := 0
	for _, p := range list.Arr() {
		if p.Get("active").Bool() {
			active++
			str(t, "the active one", p.Get("name"), "B")
		}
	}
	eq(t, "one active split", active, 1)

	// Stopping a split that is not the followed one changes nothing; stopping the followed one clears it.
	status(t, del(t, "/programs/"+a+"/active", u.Token), 204)
	str(t, "still B", ok(t, get(t, "/active-program", u.Token)).Get("program").Get("name"), "B")
	status(t, del(t, "/programs/"+b+"/active", u.Token), 204)
	notFound(t, get(t, "/active-program", u.Token))

	// Deleting the followed split stops following it.
	status(t, put(t, "/programs/"+a+"/active", u.Token, nil), 204)
	noContent(t, del(t, "/programs/"+a, u.Token))
	notFound(t, get(t, "/active-program", u.Token))

	// Someone else's split cannot be followed.
	other := newUser(t, "other")
	notFound(t, put(t, "/programs/"+b+"/active", other.Token, nil))
	notFound(t, del(t, "/programs/"+b+"/active", other.Token))
	notFound(t, get(t, "/active-program", other.Token))
}

func TestStartingAWorkoutFromADay(t *testing.T) {
	t.Parallel()
	requireDB(t)
	u := newUser(t, "starter")
	barbell, incline := tagBySlug(t, u.Token, "barbell"), tagBySlug(t, u.Token, "incline")
	p := newProgram(t, u.Token, "Plan")
	id := p.Get("id").Str()
	addDay(t, u.Token, id, "Push")
	p = addDay(t, u.Token, id, "Pull")
	push, pull := dayNamed(t, p, "Push").Get("id").Str(), dayNamed(t, p, "Pull").Get("id").Str()
	addPlanned(t, u.Token, push, map[string]any{"exercise_id": exerciseBySlug(t, u.Token, "bench-press"), "tag_ids": []string{barbell, incline}, "notes": "pause"})
	addPlanned(t, u.Token, push, map[string]any{"exercise_id": exerciseBySlug(t, u.Token, "overhead-press")})
	// A retired exercise is added as the one it was merged into.
	addPlanned(t, u.Token, push, map[string]any{"exercise_id": sql(t, "select id from exercises where slug = 'hammer-curl'")})
	addPlanned(t, u.Token, pull, map[string]any{"exercise_id": exerciseBySlug(t, u.Token, "lat-pulldown")})
	status(t, put(t, "/programs/"+id+"/active", u.Token, nil), 204)

	// Before anything is done, the first day is next.
	plan := ok(t, get(t, "/active-program", u.Token)).JSON
	str(t, "first day is next", plan.Get("next_day_id"), push)

	w := created(t, post(t, "/program-days/"+push+"/start", u.Token, map[string]any{})).JSON
	exs := w.Get("exercises")
	arrayLen(t, "the day's exercises", exs, 3)
	sameStrings(t, "in order", strs(exs, "exercise_name"), []string{"Bench Press", "Overhead Press", "Bicep Curl"})
	str(t, "variations carried over", exs.Idx(0).Get("variant_key"), "barbell+incline")
	arrayLen(t, "tags", exs.Idx(0).Get("tags"), 2)
	str(t, "planned note carried over", exs.Idx(0).Get("notes"), "pause")
	null(t, "other exercises have no note", exs.Idx(1).Get("notes"))
	emptyArray(t, "no sets yet", exs.Idx(0).Get("sets"))
	num(t, "positions", exs.Idx(2).Get("position"), 3)
	null(t, "not finished", w.Get("ended_at"))
	eq(t, "remembers the day", sql(t, "select program_day_id from workouts where id = '"+w.Get("id").Str()+"'"), push)

	// It is an ordinary workout: it appears in history and can be finished.
	ok(t, get(t, "/workouts/"+w.Get("id").Str(), u.Token))
	ok(t, post(t, "/workouts/"+w.Get("id").Str()+"/finish", u.Token, map[string]any{}))

	// The day after the one just done is next, and the day knows when it was done.
	plan = ok(t, get(t, "/active-program", u.Token)).JSON
	str(t, "next day", plan.Get("next_day_id"), pull)
	isTrue(t, "push was done", plan.Get("days").Idx(0).Get("last_done_at").IsString())
	null(t, "pull was not", plan.Get("days").Idx(1).Get("last_done_at"))
	w2 := created(t, post(t, "/program-days/"+pull+"/start", u.Token, nil)).JSON
	arrayLen(t, "pull exercises", w2.Get("exercises"), 1)
	ok(t, post(t, "/workouts/"+w2.Get("id").Str()+"/finish", u.Token, map[string]any{}))
	str(t, "wraps round", ok(t, get(t, "/active-program", u.Token)).Get("next_day_id"), push)

	// A day can be started whatever is next, with the usual options.
	w3 := created(t, post(t, "/program-days/"+push+"/start", u.Token, map[string]any{"title": "Heavy push", "timezone": "Asia/Kolkata"})).JSON
	str(t, "title", w3.Get("title"), "Heavy push")
	str(t, "timezone", w3.Get("timezone"), "Asia/Kolkata")
	errBody(t, post(t, "/program-days/"+push+"/start", u.Token, map[string]any{"timezone": "Nowhere/Land"}), 400, "unknown timezone", "")

	// Not someone else's day.
	other := newUser(t, "intruder")
	notFound(t, post(t, "/program-days/"+push+"/start", other.Token, map[string]any{}))
	notFound(t, post(t, "/program-days/"+newUUID()+"/start", u.Token, map[string]any{}))
	unauthorized(t, post(t, "/program-days/"+push+"/start", "", map[string]any{}))
}

func TestAnEmptyDayStartsAnEmptyWorkout(t *testing.T) {
	t.Parallel()
	u := newUser(t, "emptyday")
	p := newProgram(t, u.Token, "Rest")
	p = addDay(t, u.Token, p.Get("id").Str(), "Nothing")
	w := created(t, post(t, "/program-days/"+p.Get("days").Idx(0).Get("id").Str()+"/start", u.Token, nil)).JSON
	emptyArray(t, "exercises", w.Get("exercises"))
}

func templateIDs(list Val) []string { return strs(list, "id") }

func TestSplitTemplatesAreMadeByAdminsAndCopiedByEveryone(t *testing.T) {
	t.Parallel()
	requireDB(t)
	admin, user := roleUser(t, "tpladmin", "admin"), newUser(t, "tpluser")
	name := "Tpl " + randLetters(8)
	unauthorized(t, get(t, "/split-templates", ""))
	errBody(t, post(t, "/admin/split-templates", user.Token, map[string]any{"name": name}), 403, "only admins can make templates", "forbidden")
	status(t, post(t, "/admin/split-templates", admin.Token, map[string]any{"name": " "}), 400)

	tpl := created(t, post(t, "/admin/split-templates", admin.Token, map[string]any{"name": name, "description": "Two days"})).JSON
	eq(t, "field count", tpl.Len(), 7)
	isTrue(t, "flagged as a template", tpl.Get("is_template").Bool())
	id := tpl.Get("id").Str()

	// It is edited like any split, by its owner, and holds catalog exercises only.
	barbell, incline := tagBySlug(t, admin.Token, "barbell"), tagBySlug(t, admin.Token, "incline")
	addDay(t, admin.Token, id, "Push")
	p := addDay(t, admin.Token, id, "Pull")
	push, pull := dayNamed(t, p, "Push").Get("id").Str(), dayNamed(t, p, "Pull").Get("id").Str()
	addPlanned(t, admin.Token, push, map[string]any{
		"exercise_id": exerciseBySlug(t, admin.Token, "bench-press"), "tag_ids": []string{barbell, incline},
		"target_sets": 4, "rep_min": 5, "rep_max": 8, "notes": "pause",
	})
	addPlanned(t, admin.Token, pull, map[string]any{"exercise_id": exerciseBySlug(t, admin.Token, "lat-pulldown")})
	private := sql(t, "insert into exercises (name, kind, status, created_by) values ('Mine "+randLetters(8)+"', 'weight_reps', 'user', '"+admin.ID+"') returning id")
	errBody(t, post(t, "/program-days/"+push+"/exercises", admin.Token, map[string]any{"exercise_id": private}), 400, "unknown exercise", "")
	notFound(t, get(t, "/programs/"+id, user.Token))

	// A template is not in its owner's own list, but everyone can list and read it.
	isTrue(t, "not among the admin's splits", !contains(templateIDs(ok(t, get(t, "/programs", admin.Token)).JSON), id))
	var summary Val
	for _, s := range ok(t, get(t, "/split-templates", user.Token)).JSON.Arr() {
		if s.Get("id").Str() == id {
			summary = s
		}
	}
	eq(t, "summary field count", summary.Len(), 6)
	isTrue(t, "mine for the owner", func() bool {
		for _, s := range ok(t, get(t, "/split-templates", admin.Token)).JSON.Arr() {
			if s.Get("id").Str() == id {
				return s.Get("mine").Bool()
			}
		}
		return false
	}())
	isTrue(t, "not mine for others", !summary.Get("mine").Bool())
	str(t, "listed name", summary.Get("name"), name)
	num(t, "day_count", summary.Get("day_count"), 2)
	num(t, "exercise_count", summary.Get("exercise_count"), 2)
	seen := ok(t, get(t, "/split-templates/"+id, user.Token)).JSON
	arrayLen(t, "days", seen.Get("days"), 2)
	notFound(t, get(t, "/split-templates/"+newUUID(), user.Token))
	own := newProgram(t, user.Token, "Not a template")
	notFound(t, get(t, "/split-templates/"+own.Get("id").Str(), user.Token))
	notFound(t, post(t, "/split-templates/"+own.Get("id").Str()+"/use", user.Token, nil))

	// Using it copies it: an ordinary split of the caller's, with everything filled in.
	copyP := created(t, post(t, "/split-templates/"+id+"/use", user.Token, nil)).JSON
	isTrue(t, "the copy is not a template", !copyP.Get("is_template").Bool())
	str(t, "named like the template", copyP.Get("name"), name)
	ex := dayNamed(t, copyP, "Push").Get("exercises").Idx(0)
	str(t, "variations", ex.Get("variant_key"), "barbell+incline")
	num(t, "sets", ex.Get("target_sets"), 4)
	str(t, "notes", ex.Get("notes"), "pause")
	sameStrings(t, "day order", strs(copyP.Get("days"), "name"), []string{"Push", "Pull"})
	isTrue(t, "its own ids", copyP.Get("id").Str() != id && ex.Get("id").Str() != seen.Get("days").Idx(0).Get("exercises").Idx(0).Get("id").Str())
	eq(t, "remembers where it came from", sql(t, "select forked_from_id from programs where id = '"+copyP.Get("id").Str()+"'"), id)
	isTrue(t, "in the caller's list, not followed", func() bool {
		for _, s := range ok(t, get(t, "/programs", user.Token)).JSON.Arr() {
			if s.Get("id").Str() == copyP.Get("id").Str() {
				return !s.Get("active").Bool()
			}
		}
		return false
	}())
	notFound(t, get(t, "/active-program", user.Token))

	// Changing the template later never reaches the copy; deleting it leaves copies alone.
	ok(t, patch(t, "/program-days/"+push, admin.Token, map[string]any{"name": "Push (new)"}))
	str(t, "copy unchanged", ok(t, get(t, "/programs/"+copyP.Get("id").Str(), user.Token)).Get("days").Idx(0).Get("name"), "Push")

	// Following on the way in.
	followed := created(t, post(t, "/split-templates/"+id+"/use", user.Token, map[string]any{"follow": true})).JSON
	str(t, "now following the new copy", ok(t, get(t, "/active-program", user.Token)).Get("program").Get("id"), followed.Get("id").Str())

	noContent(t, del(t, "/programs/"+id, admin.Token))
	isTrue(t, "gone from the list", !contains(templateIDs(ok(t, get(t, "/split-templates", user.Token)).JSON), id))
	notFound(t, get(t, "/split-templates/"+id, user.Token))
	ok(t, get(t, "/programs/"+copyP.Get("id").Str(), user.Token))
}

func TestUsingATemplateRespectsTheSplitLimit(t *testing.T) {
	t.Parallel()
	admin, user := roleUser(t, "tpllimitadmin", "admin"), newUser(t, "tpllimit")
	tpl := created(t, post(t, "/admin/split-templates", admin.Token, map[string]any{"name": "Limit " + randLetters(8)})).JSON
	for i := 0; i < 20; i++ {
		newProgram(t, user.Token, "Split")
	}
	errBody(t, post(t, "/split-templates/"+tpl.Get("id").Str()+"/use", user.Token, nil), 409, "you have as many splits as you can keep: delete one first", "too_many_programs")
	noContent(t, del(t, "/programs/"+tpl.Get("id").Str(), admin.Token))
}

func TestExportingAndImportingASplit(t *testing.T) {
	t.Parallel()
	requireDB(t)
	a, b := newUser(t, "exporter"), newUser(t, "importer")
	barbell, incline := tagBySlug(t, a.Token, "barbell"), tagBySlug(t, a.Token, "incline")
	p := newProgram(t, a.Token, "Shared Split")
	id := p.Get("id").Str()
	p = addDay(t, a.Token, id, "Push")
	push := p.Get("days").Idx(0).Get("id").Str()
	addPlanned(t, a.Token, push, map[string]any{
		"exercise_id": exerciseBySlug(t, a.Token, "bench-press"), "tag_ids": []string{incline, barbell},
		"target_sets": 4, "rep_min": 5, "rep_max": 8, "notes": "pause",
	})
	custom := sql(t, "insert into exercises (name, kind, status, created_by) values ('Zottman "+randLetters(6)+"', 'weight_reps', 'user', '"+a.ID+"') returning id")
	addPlanned(t, a.Token, push, map[string]any{"exercise_id": custom})

	// The file names things by slug, so it means the same in any account.
	unauthorized(t, get(t, "/programs/"+id+"/export", ""))
	notFound(t, get(t, "/programs/"+id+"/export", b.Token))
	doc := ok(t, get(t, "/programs/"+id+"/export", a.Token)).JSON
	eq(t, "field count", doc.Len(), 5)
	str(t, "format", doc.Get("format"), "metamorph.split")
	num(t, "version", doc.Get("version"), 1)
	str(t, "name", doc.Get("name"), "Shared Split")
	ex := doc.Get("days").Idx(0).Get("exercises").Idx(0)
	eq(t, "exercise field count", ex.Len(), 7)
	str(t, "slug", ex.Get("slug"), "bench-press")
	var tagSlugs []string
	for _, tag := range ex.Get("tags").Arr() {
		tagSlugs = append(tagSlugs, tag.Str())
	}
	sameStrings(t, "variations by slug, in order", tagSlugs, []string{"barbell", "incline"})
	num(t, "sets", ex.Get("target_sets"), 4)
	str(t, "notes", ex.Get("notes"), "pause")
	null(t, "an exercise made by its owner has no slug", doc.Get("days").Idx(0).Get("exercises").Idx(1).Get("slug"))

	// Importing makes a new split of the caller's and reports what it left out.
	res := created(t, post(t, "/programs/import", b.Token, doc.v)).JSON
	eq(t, "result field count", res.Len(), 2)
	imp := res.Get("program")
	str(t, "name", imp.Get("name"), "Shared Split")
	isTrue(t, "its own split", imp.Get("id").Str() != id)
	got := imp.Get("days").Idx(0).Get("exercises")
	arrayLen(t, "the custom exercise was left out", got, 1)
	str(t, "variations", got.Idx(0).Get("variant_key"), "barbell+incline")
	num(t, "reps", got.Idx(0).Get("rep_max"), 8)
	str(t, "note", got.Idx(0).Get("notes"), "pause")
	arrayLen(t, "what was left out", res.Get("skipped"), 1)
	isTrue(t, "says which exercise", strings.Contains(res.Get("skipped").Idx(0).Str(), "Zottman"))
	isTrue(t, "in the importer's list", contains(templateIDs(ok(t, get(t, "/programs", b.Token)).JSON), imp.Get("id").Str()))
	// Your own file imports too.
	created(t, post(t, "/programs/import", a.Token, doc.v))

	// Unknown exercises and variations are left out, and named; a retired exercise becomes its replacement.
	file := func(mut func(m map[string]any)) map[string]any {
		m := map[string]any{
			"format": "metamorph.split", "version": 1, "name": "File", "description": nil,
			"days": []any{map[string]any{"name": "D", "exercises": []any{}}},
		}
		mut(m)
		return m
	}
	exercise := func(slug any, tags []string, extra map[string]any) map[string]any {
		e := map[string]any{"slug": slug, "name": "X", "tags": tags, "target_sets": nil, "rep_min": nil, "rep_max": nil, "notes": nil}
		for k, v := range extra {
			e[k] = v
		}
		return e
	}
	withExercises := func(exs ...any) map[string]any {
		return file(func(m map[string]any) { m["days"] = []any{map[string]any{"name": "D", "exercises": exs}} })
	}
	r := created(t, post(t, "/programs/import", b.Token, withExercises(
		exercise("no-such-exercise", []string{}, nil),
		exercise("hammer-curl", []string{"no-such-tag", "barbell"}, nil),
		exercise("squat", []string{}, nil),
	))).JSON
	sameStrings(t, "kept", exerciseNames(r.Get("program").Get("days").Idx(0)), []string{"Bicep Curl", "Squat"})
	str(t, "known variation kept", r.Get("program").Get("days").Idx(0).Get("exercises").Idx(0).Get("variant_key"), "barbell")
	arrayLen(t, "two things left out", r.Get("skipped"), 2)

	// Anything that is not a valid split is refused, with what is wrong.
	bad := func(want string, body map[string]any) {
		t.Helper()
		errBody(t, post(t, "/programs/import", b.Token, body), 400, want, "")
	}
	bad("this is not a Metamorph split file", file(func(m map[string]any) { m["format"] = "something else" }))
	bad("this is not a Metamorph split file", file(func(m map[string]any) { m["version"] = 0 }))
	bad("this file was made by a newer version of Metamorph: update the app to open it", file(func(m map[string]any) { m["version"] = 2 }))
	bad("name must not be empty", file(func(m map[string]any) { m["name"] = "  " }))
	bad("name must be at most 60 characters", file(func(m map[string]any) { m["name"] = randLetters(61) }))
	bad("a split needs at least one day", file(func(m map[string]any) { m["days"] = []any{} }))
	bad("a split can have at most 14 days", file(func(m map[string]any) {
		days := []any{}
		for i := 0; i < 15; i++ {
			days = append(days, map[string]any{"name": "D", "exercises": []any{}})
		}
		m["days"] = days
	}))
	many := []any{}
	for i := 0; i < 31; i++ {
		many = append(many, exercise("squat", []string{}, nil))
	}
	bad("D has more than 30 exercises", withExercises(many...))
	bad("D: X: target_sets must be 1 to 20", withExercises(exercise("squat", []string{}, map[string]any{"target_sets": 0})))
	bad("D: X: rep_min must not be more than rep_max", withExercises(exercise("squat", []string{}, map[string]any{"rep_min": 9, "rep_max": 8})))
	bad("an exercise in D has more than 10 variations", withExercises(exercise("squat", []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"}, nil)))
	status(t, post(t, "/programs/import", b.Token, "not an object"), 400)
	unauthorized(t, post(t, "/programs/import", "", doc.v))
}

func TestImportRespectsTheSplitLimit(t *testing.T) {
	t.Parallel()
	u := newUser(t, "importlimit")
	for i := 0; i < 20; i++ {
		newProgram(t, u.Token, "Split")
	}
	body := map[string]any{"format": "metamorph.split", "version": 1, "name": "One more", "description": nil, "days": []any{map[string]any{"name": "D", "exercises": []any{}}}}
	errBody(t, post(t, "/programs/import", u.Token, body), 409, "you have as many splits as you can keep: delete one first", "too_many_programs")
}

func TestFriendsCanSeeAndCopyTheActiveSplit(t *testing.T) {
	t.Parallel()
	a, b, stranger := newUser(t, "viewer"), newUser(t, "owner"), newUser(t, "strange")
	barbell := tagBySlug(t, b.Token, "barbell")
	p := newProgram(t, b.Token, "Mine "+randLetters(5))
	id := p.Get("id").Str()
	p = addDay(t, b.Token, id, "Push")
	day := p.Get("days").Idx(0).Get("id").Str()
	addPlanned(t, b.Token, day, map[string]any{"exercise_id": exerciseBySlug(t, b.Token, "bench-press"), "tag_ids": []string{barbell}, "target_sets": 3})
	private := sql(t, "insert into exercises (name, kind, status, created_by) values ('Own "+randLetters(6)+"', 'weight_reps', 'user', '"+b.ID+"') returning id")
	addPlanned(t, b.Token, day, map[string]any{"exercise_id": private})

	// Nothing until they follow a split, and nothing for anyone who is not a friend.
	befriend(t, a, b)
	notFound(t, get(t, "/people/"+b.ID+"/active-program", a.Token))
	status(t, put(t, "/programs/"+id+"/active", b.Token, nil), 204)
	notFound(t, get(t, "/people/"+b.ID+"/active-program", stranger.Token))
	notFound(t, post(t, "/people/"+b.ID+"/active-program/copy", stranger.Token, nil))
	unauthorized(t, get(t, "/people/"+b.ID+"/active-program", ""))

	seen := ok(t, get(t, "/people/"+b.ID+"/active-program", a.Token)).JSON
	eq(t, "field count", seen.Len(), 7)
	str(t, "their split", seen.Get("id"), id)
	arrayLen(t, "exercises", seen.Get("days").Idx(0).Get("exercises"), 2)
	ok(t, get(t, "/people/"+b.ID+"/active-program", b.Token))

	// A copy is the viewer's own, without the owner's own exercises.
	c := created(t, post(t, "/people/"+b.ID+"/active-program/copy", a.Token, map[string]any{"follow": true})).JSON
	isTrue(t, "a new split", c.Get("id").Str() != id)
	arrayLen(t, "the owner's own exercise is left out", c.Get("days").Idx(0).Get("exercises"), 1)
	str(t, "variations", c.Get("days").Idx(0).Get("exercises").Idx(0).Get("variant_key"), "barbell")
	str(t, "followed", ok(t, get(t, "/active-program", a.Token)).Get("program").Get("id"), c.Get("id").Str())
	notFound(t, get(t, "/programs/"+id, a.Token))

	// Stopping to follow hides it again; blocking does too.
	status(t, del(t, "/programs/"+id+"/active", b.Token), 204)
	notFound(t, get(t, "/people/"+b.ID+"/active-program", a.Token))
	status(t, put(t, "/programs/"+id+"/active", b.Token, nil), 204)
	ok(t, get(t, "/people/"+b.ID+"/active-program", a.Token))
	noContent(t, put(t, "/people/"+a.ID+"/block", b.Token, map[string]any{}))
	notFound(t, get(t, "/people/"+b.ID+"/active-program", a.Token))
}
