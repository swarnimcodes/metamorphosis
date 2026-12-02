package acceptance

import "testing"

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
	eq(t, "field count", p.Len(), 6)
	isTrue(t, "id is a uuid", uuidish(p.Get("id").Str()))
	str(t, "name trimmed", p.Get("name"), "Push Pull Legs")
	str(t, "description", p.Get("description"), "Six days")
	emptyArray(t, "days", p.Get("days"))
	id := p.Get("id").Str()

	list := ok(t, get(t, "/programs", u.Token)).JSON
	arrayLen(t, "one split", list, 1)
	eq(t, "summary field count", list.Idx(0).Len(), 6)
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
