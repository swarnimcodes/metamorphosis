// Package program is splits: a program has days, a day has exercises (with variation tags and targets).
//
// Every mutation returns the whole program, so a client replaces one cached document. The layout call sets the
// days and the exercises in them in one write, and refuses a layout that is not exactly the current set of ids,
// so a stale screen cannot drop what another screen added.
package program

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/smarniw/metamorphosis/internal/db"
	"github.com/smarniw/metamorphosis/internal/domain"
)

// Limits, so one account cannot grow without bound.
const (
	maxPrograms       = 20
	maxDays           = 14
	maxDayExercises   = 30
	maxProgramName    = 60
	maxDayName        = 40
	maxDescription    = 500
	maxNotes          = 500
	maxSets           = 20
	maxReps           = 100
	layoutStaleCode   = "layout_stale"
	layoutStaleReason = "this split changed somewhere else: reload it and try again"
)

// Store is the database access the service needs. *db.Queries satisfies it.
type Store interface {
	ListPrograms(ctx context.Context, userID uuid.UUID) ([]db.ListProgramsRow, error)
	CountPrograms(ctx context.Context, userID uuid.UUID) (int64, error)
	InsertProgram(ctx context.Context, arg db.InsertProgramParams) (uuid.UUID, error)
	GetProgram(ctx context.Context, arg db.GetProgramParams) (db.GetProgramRow, error)
	LockProgram(ctx context.Context, arg db.LockProgramParams) (uuid.UUID, error)
	UpdateProgram(ctx context.Context, arg db.UpdateProgramParams) (int64, error)
	DeleteProgram(ctx context.Context, arg db.DeleteProgramParams) (int64, error)
	ListProgramDays(ctx context.Context, programID uuid.UUID) ([]db.ListProgramDaysRow, error)
	ListProgramDayExercises(ctx context.Context, programID uuid.UUID) ([]db.ListProgramDayExercisesRow, error)
	ListProgramDayTags(ctx context.Context, programID uuid.UUID) ([]db.ListProgramDayTagsRow, error)
	CountProgramDays(ctx context.Context, programID uuid.UUID) (int64, error)
	NextProgramDayPosition(ctx context.Context, programID uuid.UUID) (int32, error)
	InsertProgramDay(ctx context.Context, arg db.InsertProgramDayParams) (uuid.UUID, error)
	ProgramOfDay(ctx context.Context, arg db.ProgramOfDayParams) (uuid.UUID, error)
	RenameProgramDay(ctx context.Context, arg db.RenameProgramDayParams) (int64, error)
	DeleteProgramDay(ctx context.Context, id uuid.UUID) (int64, error)
	DeleteProgramDayExercises(ctx context.Context, programDayID uuid.UUID) error
	CountProgramDayExercises(ctx context.Context, programDayID uuid.UUID) (int64, error)
	NextProgramDayExercisePosition(ctx context.Context, programDayID uuid.UUID) (int32, error)
	ResolveWorkoutExercise(ctx context.Context, arg db.ResolveWorkoutExerciseParams) (uuid.UUID, error)
	InsertProgramDayExercise(ctx context.Context, arg db.InsertProgramDayExerciseParams) (uuid.UUID, error)
	InsertProgramDayExerciseTags(ctx context.Context, arg db.InsertProgramDayExerciseTagsParams) error
	ProgramOfDayExercise(ctx context.Context, arg db.ProgramOfDayExerciseParams) (uuid.UUID, error)
	SetProgramDayExerciseTargets(ctx context.Context, arg db.SetProgramDayExerciseTargetsParams) error
	DeleteProgramDayExercise(ctx context.Context, id uuid.UUID) error
	SetProgramDayPositions(ctx context.Context, arg db.SetProgramDayPositionsParams) error
	SetProgramExercisePlacements(ctx context.Context, arg db.SetProgramExercisePlacementsParams) error
	ActiveProgramID(ctx context.Context, userID uuid.UUID) (uuid.UUID, error)
	EndUserEnrollments(ctx context.Context, userID uuid.UUID) error
	InsertEnrollment(ctx context.Context, arg db.InsertEnrollmentParams) error
	EndProgramEnrollments(ctx context.Context, programID uuid.UUID) error
	LastDoneByDay(ctx context.Context, arg db.LastDoneByDayParams) ([]db.LastDoneByDayRow, error)
	GetTemplate(ctx context.Context, id uuid.UUID) (db.GetTemplateRow, error)
	ListTemplates(ctx context.Context, userID uuid.UUID) ([]db.ListTemplatesRow, error)
	InsertTemplate(ctx context.Context, arg db.InsertTemplateParams) (uuid.UUID, error)
	InsertProgramCopy(ctx context.Context, arg db.InsertProgramCopyParams) (uuid.UUID, error)
	ProgramIsTemplate(ctx context.Context, id uuid.UUID) (bool, error)
	ProgramUserRole(ctx context.Context, id uuid.UUID) (db.UserRole, error)
	ResolveOfficialExercise(ctx context.Context, id uuid.UUID) (uuid.UUID, error)
	OfficialExerciseBySlug(ctx context.Context, slug *string) (uuid.UUID, error)
	TagsBySlugs(ctx context.Context, slugs []string) ([]db.TagsBySlugsRow, error)
}

var _ Store = (*db.Queries)(nil)

// Service holds the split rules.
type Service struct {
	store Store
	tx    func(ctx context.Context, fn func(Store) error) error
}

// NewService builds the service. inTx is db.InTx bound to the pool.
func NewService(store Store, inTx func(ctx context.Context, fn func(*db.Queries) error) error) *Service {
	return &Service{store: store, tx: func(ctx context.Context, fn func(Store) error) error {
		return inTx(ctx, func(q *db.Queries) error { return fn(q) })
	}}
}

// Summary is a split in a list.
type Summary struct {
	ID            uuid.UUID
	Name          string
	Description   *string
	UpdatedAt     time.Time
	Active        bool
	DayCount      int64
	ExerciseCount int64
}

// Tag is a variation tag on a day exercise.
type Tag struct {
	ID       uuid.UUID
	Slug     string
	Name     string
	Category string
}

// Exercise is an exercise planned on a day.
type Exercise struct {
	ID           uuid.UUID
	ExerciseID   uuid.UUID
	ExerciseName string
	// ExerciseSlug is the catalog exercise's stable name; nil for an exercise someone made themselves.
	ExerciseSlug *string
	Kind         string
	Position     int32
	VariantKey   string
	TargetSets   *int32
	RepMin       *int32
	RepMax       *int32
	Notes        *string
	Tags         []Tag
}

// Day is one day of a split.
type Day struct {
	ID        uuid.UUID
	Name      string
	Position  int32
	Exercises []Exercise
}

// Program is a split with everything in it.
type Program struct {
	ID          uuid.UUID
	Name        string
	Description *string
	// IsTemplate marks a split an admin offers to everyone.
	IsTemplate bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
	Days       []Day
}

// Targets are what a day asks of an exercise. Every field is optional.
type Targets struct {
	TargetSets *int32
	RepMin     *int32
	RepMax     *int32
	Notes      *string
}

// AddExerciseInput plans an exercise on a day.
type AddExerciseInput struct {
	ExerciseID *uuid.UUID
	TagIDs     []uuid.UUID
	Targets
}

// DayLayout is one day of a layout: the exercises on it, in order.
type DayLayout struct {
	ID          uuid.UUID
	ExerciseIDs []uuid.UUID
}

func name(label string, v string, max int) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", domain.Invalid("%s must not be empty", label)
	}
	if utf8.RuneCountInString(v) > max {
		return "", domain.Invalid("%s must be at most %d characters", label, max)
	}
	return v, nil
}

func text(label string, v *string, max int) (*string, error) {
	if v == nil {
		return nil, nil
	}
	t := strings.TrimSpace(*v)
	if utf8.RuneCountInString(t) > max {
		return nil, domain.Invalid("%s must be at most %d characters", label, max)
	}
	if t == "" {
		return nil, nil
	}
	return &t, nil
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.NotFound()
	}
	return err
}

func validTargets(t Targets) (Targets, error) {
	if t.TargetSets != nil && (*t.TargetSets < 1 || *t.TargetSets > maxSets) {
		return t, domain.Invalid("target_sets must be 1 to %d", maxSets)
	}
	if t.RepMin != nil && (*t.RepMin < 1 || *t.RepMin > maxReps) {
		return t, domain.Invalid("rep_min must be 1 to %d", maxReps)
	}
	if t.RepMax != nil && (*t.RepMax < 1 || *t.RepMax > maxReps) {
		return t, domain.Invalid("rep_max must be 1 to %d", maxReps)
	}
	if t.RepMin != nil && t.RepMax != nil && *t.RepMin > *t.RepMax {
		return t, domain.Invalid("rep_min must not be more than rep_max")
	}
	n, err := text("notes", t.Notes, maxNotes)
	if err != nil {
		return t, err
	}
	t.Notes = n
	return t, nil
}

// List is the caller's splits, most recently changed first.
func (s *Service) List(ctx context.Context, user uuid.UUID) ([]Summary, error) {
	rows, err := s.store.ListPrograms(ctx, user)
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(rows))
	for _, r := range rows {
		out = append(out, Summary(r))
	}
	return out, nil
}

// Get is one split, when it is the caller's.
func (s *Service) Get(ctx context.Context, user, id uuid.UUID) (Program, error) {
	return load(ctx, s.store, user, id)
}

// Create starts an empty split.
func (s *Service) Create(ctx context.Context, user uuid.UUID, programName string, description *string) (Program, error) {
	n, err := name("name", programName, maxProgramName)
	if err != nil {
		return Program{}, err
	}
	d, err := text("description", description, maxDescription)
	if err != nil {
		return Program{}, err
	}
	var id uuid.UUID
	err = s.tx(ctx, func(st Store) error {
		count, err := st.CountPrograms(ctx, user)
		if err != nil {
			return err
		}
		if count >= maxPrograms {
			return domain.Conflict("too_many_programs", "you have as many splits as you can keep: delete one first")
		}
		id, err = st.InsertProgram(ctx, db.InsertProgramParams{UserID: user, Name: n, Description: d})
		return err
	})
	if err != nil {
		return Program{}, err
	}
	return load(ctx, s.store, user, id)
}

// Update renames a split or changes its description. Nil leaves a field as it is.
func (s *Service) Update(ctx context.Context, user, id uuid.UUID, newName, description *string) (Program, error) {
	var n *string
	if newName != nil {
		v, err := name("name", *newName, maxProgramName)
		if err != nil {
			return Program{}, err
		}
		n = &v
	}
	d, err := text("description", description, maxDescription)
	if err != nil {
		return Program{}, err
	}
	rows, err := s.store.UpdateProgram(ctx, db.UpdateProgramParams{ID: id, UserID: user, Name: n, Description: d})
	if err != nil {
		return Program{}, err
	}
	if rows == 0 {
		return Program{}, domain.NotFound()
	}
	return load(ctx, s.store, user, id)
}

// Delete removes a split. If it was the one being followed, that ends too.
func (s *Service) Delete(ctx context.Context, user, id uuid.UUID) error {
	return s.tx(ctx, func(st Store) error {
		rows, err := st.DeleteProgram(ctx, db.DeleteProgramParams{ID: id, UserID: user})
		if err != nil {
			return err
		}
		if rows == 0 {
			return domain.NotFound()
		}
		return st.EndProgramEnrollments(ctx, id)
	})
}

// Activate makes a split the one being followed, ending whichever was before.
func (s *Service) Activate(ctx context.Context, user, id uuid.UUID) error {
	return s.tx(ctx, func(st Store) error {
		if _, err := st.LockProgram(ctx, db.LockProgramParams{ID: id, UserID: user}); err != nil {
			return notFound(err)
		}
		if err := st.EndUserEnrollments(ctx, user); err != nil {
			return err
		}
		return st.InsertEnrollment(ctx, db.InsertEnrollmentParams{UserID: user, ProgramID: id})
	})
}

// Deactivate stops following a split. Doing it for a split that is not the active one changes nothing.
func (s *Service) Deactivate(ctx context.Context, user, id uuid.UUID) error {
	return s.tx(ctx, func(st Store) error {
		if _, err := st.LockProgram(ctx, db.LockProgramParams{ID: id, UserID: user}); err != nil {
			return notFound(err)
		}
		return st.EndProgramEnrollments(ctx, id)
	})
}

// DayStatus is when a day was last started as a workout.
type DayStatus struct {
	ID         uuid.UUID
	LastDoneAt *time.Time
}

// Plan is the split being followed, with when each day was last done and the day to do next.
type Plan struct {
	Program   Program
	Days      []DayStatus
	NextDayID *uuid.UUID
}

// ActivePlan is the split the caller is following. It answers not found when they follow none.
func (s *Service) ActivePlan(ctx context.Context, user uuid.UUID) (Plan, error) {
	id, err := s.store.ActiveProgramID(ctx, user)
	if err != nil {
		return Plan{}, notFound(err)
	}
	p, err := load(ctx, s.store, user, id)
	if err != nil {
		return Plan{}, err
	}
	rows, err := s.store.LastDoneByDay(ctx, db.LastDoneByDayParams{ProgramID: id, UserID: user})
	if err != nil {
		return Plan{}, err
	}
	last := make(map[uuid.UUID]time.Time, len(rows))
	for _, r := range rows {
		last[r.ProgramDayID] = r.LastDoneAt
	}
	plan := Plan{Program: p, Days: make([]DayStatus, 0, len(p.Days)), NextDayID: NextDay(p.Days, last)}
	for _, d := range p.Days {
		st := DayStatus{ID: d.ID}
		if t, ok := last[d.ID]; ok {
			t := t
			st.LastDoneAt = &t
		}
		plan.Days = append(plan.Days, st)
	}
	return plan, nil
}

// NextDay is the day after the one done most recently, wrapping round; the first day when none has been done.
// It is only the default: someone can start any day.
func NextDay(days []Day, last map[uuid.UUID]time.Time) *uuid.UUID {
	if len(days) == 0 {
		return nil
	}
	latest := -1
	var latestAt time.Time
	for i, d := range days {
		t, ok := last[d.ID]
		if !ok {
			continue
		}
		if latest < 0 || t.After(latestAt) {
			latest, latestAt = i, t
		}
	}
	next := days[(latest+1)%len(days)].ID
	return &next
}

// AddDay adds a day at the end.
func (s *Service) AddDay(ctx context.Context, user, programID uuid.UUID, dayName string) (Program, error) {
	n, err := name("name", dayName, maxDayName)
	if err != nil {
		return Program{}, err
	}
	err = s.tx(ctx, func(st Store) error {
		if _, err := st.LockProgram(ctx, db.LockProgramParams{ID: programID, UserID: user}); err != nil {
			return notFound(err)
		}
		count, err := st.CountProgramDays(ctx, programID)
		if err != nil {
			return err
		}
		if count >= maxDays {
			return domain.Conflict("too_many_days", "a split can have at most 14 days")
		}
		pos, err := st.NextProgramDayPosition(ctx, programID)
		if err != nil {
			return err
		}
		_, err = st.InsertProgramDay(ctx, db.InsertProgramDayParams{ProgramID: programID, Name: n, Position: pos})
		return err
	})
	if err != nil {
		return Program{}, err
	}
	return load(ctx, s.store, user, programID)
}

// lockDay finds the split a day belongs to and holds it until the transaction ends.
func lockDay(ctx context.Context, st Store, user, dayID uuid.UUID) (uuid.UUID, error) {
	programID, err := st.ProgramOfDay(ctx, db.ProgramOfDayParams{UserID: user, ID: dayID})
	if err != nil {
		return uuid.Nil, notFound(err)
	}
	if _, err := st.LockProgram(ctx, db.LockProgramParams{ID: programID, UserID: user}); err != nil {
		return uuid.Nil, notFound(err)
	}
	return programID, nil
}

// RenameDay renames a day.
func (s *Service) RenameDay(ctx context.Context, user, dayID uuid.UUID, dayName string) (Program, error) {
	n, err := name("name", dayName, maxDayName)
	if err != nil {
		return Program{}, err
	}
	var programID uuid.UUID
	err = s.tx(ctx, func(st Store) error {
		var err error
		programID, err = lockDay(ctx, st, user, dayID)
		if err != nil {
			return err
		}
		_, err = st.RenameProgramDay(ctx, db.RenameProgramDayParams{ID: dayID, Name: n})
		return err
	})
	if err != nil {
		return Program{}, err
	}
	return load(ctx, s.store, user, programID)
}

// DeleteDay removes a day and the exercises on it.
func (s *Service) DeleteDay(ctx context.Context, user, dayID uuid.UUID) (Program, error) {
	var programID uuid.UUID
	err := s.tx(ctx, func(st Store) error {
		var err error
		programID, err = lockDay(ctx, st, user, dayID)
		if err != nil {
			return err
		}
		if err := st.DeleteProgramDayExercises(ctx, dayID); err != nil {
			return err
		}
		_, err = st.DeleteProgramDay(ctx, dayID)
		return err
	})
	if err != nil {
		return Program{}, err
	}
	return load(ctx, s.store, user, programID)
}

// AddExercise plans an exercise (with its variation tags and targets) at the end of a day. A merged exercise is
// replaced by the one it was merged into.
func (s *Service) AddExercise(ctx context.Context, user, dayID uuid.UUID, in AddExerciseInput) (Program, error) {
	if in.ExerciseID == nil {
		return Program{}, domain.Invalid("missing field `exercise_id`")
	}
	t, err := validTargets(in.Targets)
	if err != nil {
		return Program{}, err
	}
	tagIDs := in.TagIDs
	if tagIDs == nil {
		tagIDs = []uuid.UUID{}
	}
	var programID uuid.UUID
	err = s.tx(ctx, func(st Store) error {
		var err error
		programID, err = lockDay(ctx, st, user, dayID)
		if err != nil {
			return err
		}
		count, err := st.CountProgramDayExercises(ctx, dayID)
		if err != nil {
			return err
		}
		if count >= maxDayExercises {
			return domain.Conflict("too_many_exercises", "a day can have at most 30 exercises")
		}
		isTemplate, err := st.ProgramIsTemplate(ctx, programID)
		if err != nil {
			return err
		}
		var exerciseID uuid.UUID
		if isTemplate {
			// Everyone gets a copy of a template, so it can only hold exercises everyone has.
			exerciseID, err = st.ResolveOfficialExercise(ctx, *in.ExerciseID)
		} else {
			exerciseID, err = st.ResolveWorkoutExercise(ctx, db.ResolveWorkoutExerciseParams{ID: *in.ExerciseID, UserID: user})
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Invalid("unknown exercise")
		}
		if err != nil {
			return err
		}
		pos, err := st.NextProgramDayExercisePosition(ctx, dayID)
		if err != nil {
			return err
		}
		id, err := st.InsertProgramDayExercise(ctx, db.InsertProgramDayExerciseParams{
			ProgramDayID: dayID, ExerciseID: exerciseID, Position: pos,
			TargetSets: t.TargetSets, RepMin: t.RepMin, RepMax: t.RepMax, Notes: t.Notes,
		})
		if err != nil {
			return err
		}
		// The tag trigger recomputes variant_key for each inserted row.
		return st.InsertProgramDayExerciseTags(ctx, db.InsertProgramDayExerciseTagsParams{ProgramDayExerciseID: id, TagIds: tagIDs})
	})
	if err != nil {
		return Program{}, err
	}
	return load(ctx, s.store, user, programID)
}

func lockExercise(ctx context.Context, st Store, user, id uuid.UUID) (uuid.UUID, error) {
	programID, err := st.ProgramOfDayExercise(ctx, db.ProgramOfDayExerciseParams{UserID: user, ID: id})
	if err != nil {
		return uuid.Nil, notFound(err)
	}
	if _, err := st.LockProgram(ctx, db.LockProgramParams{ID: programID, UserID: user}); err != nil {
		return uuid.Nil, notFound(err)
	}
	return programID, nil
}

// SetTargets replaces what a day asks of an exercise; a field left out is cleared.
func (s *Service) SetTargets(ctx context.Context, user, id uuid.UUID, in Targets) (Program, error) {
	t, err := validTargets(in)
	if err != nil {
		return Program{}, err
	}
	var programID uuid.UUID
	err = s.tx(ctx, func(st Store) error {
		var err error
		programID, err = lockExercise(ctx, st, user, id)
		if err != nil {
			return err
		}
		return st.SetProgramDayExerciseTargets(ctx, db.SetProgramDayExerciseTargetsParams{
			ID: id, TargetSets: t.TargetSets, RepMin: t.RepMin, RepMax: t.RepMax, Notes: t.Notes,
		})
	})
	if err != nil {
		return Program{}, err
	}
	return load(ctx, s.store, user, programID)
}

// DeleteExercise takes an exercise off its day.
func (s *Service) DeleteExercise(ctx context.Context, user, id uuid.UUID) (Program, error) {
	var programID uuid.UUID
	err := s.tx(ctx, func(st Store) error {
		var err error
		programID, err = lockExercise(ctx, st, user, id)
		if err != nil {
			return err
		}
		return st.DeleteProgramDayExercise(ctx, id)
	})
	if err != nil {
		return Program{}, err
	}
	return load(ctx, s.store, user, programID)
}

// SetLayout puts the days in the given order and each exercise on the day, and at the place, the layout gives it.
// The layout must name every current day and every current exercise exactly once: anything else means the caller
// is working from an old copy, and nothing is changed.
func (s *Service) SetLayout(ctx context.Context, user, programID uuid.UUID, layout []DayLayout) (Program, error) {
	err := s.tx(ctx, func(st Store) error {
		if _, err := st.LockProgram(ctx, db.LockProgramParams{ID: programID, UserID: user}); err != nil {
			return notFound(err)
		}
		days, err := st.ListProgramDays(ctx, programID)
		if err != nil {
			return err
		}
		exercises, err := st.ListProgramDayExercises(ctx, programID)
		if err != nil {
			return err
		}
		stale := domain.Conflict(layoutStaleCode, layoutStaleReason)

		haveDays := make(map[uuid.UUID]bool, len(days))
		for _, d := range days {
			haveDays[d.ID] = true
		}
		haveExercises := make(map[uuid.UUID]bool, len(exercises))
		for _, e := range exercises {
			haveExercises[e.ID] = true
		}
		if len(layout) != len(days) {
			return stale
		}
		seenDays := make(map[uuid.UUID]bool, len(layout))
		seenExercises := make(map[uuid.UUID]bool, len(exercises))
		dayIDs := make([]uuid.UUID, 0, len(layout))
		var ids, onDay []uuid.UUID
		var positions []int32
		for _, d := range layout {
			if !haveDays[d.ID] || seenDays[d.ID] {
				return stale
			}
			seenDays[d.ID] = true
			dayIDs = append(dayIDs, d.ID)
			if len(d.ExerciseIDs) > maxDayExercises {
				return domain.Conflict("too_many_exercises", "a day can have at most 30 exercises")
			}
			for i, id := range d.ExerciseIDs {
				if !haveExercises[id] || seenExercises[id] {
					return stale
				}
				seenExercises[id] = true
				ids = append(ids, id)
				onDay = append(onDay, d.ID)
				positions = append(positions, int32(i+1)) //nolint:gosec // at most maxDayExercises
			}
		}
		if len(seenExercises) != len(haveExercises) {
			return stale
		}
		if err := st.SetProgramDayPositions(ctx, db.SetProgramDayPositionsParams{ProgramID: programID, Ids: dayIDs}); err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		return st.SetProgramExercisePlacements(ctx, db.SetProgramExercisePlacementsParams{Ids: ids, DayIds: onDay, Positions: positions})
	})
	if err != nil {
		return Program{}, err
	}
	return load(ctx, s.store, user, programID)
}

// load reads a split with its days, exercises and tags.
func load(ctx context.Context, st Store, user, id uuid.UUID) (Program, error) {
	p, err := st.GetProgram(ctx, db.GetProgramParams{ID: id, UserID: user})
	if err != nil {
		return Program{}, notFound(err)
	}
	return fill(ctx, st, p)
}

// fill adds the days, exercises and tags to a program row.
func fill(ctx context.Context, st Store, p db.GetProgramRow) (Program, error) {
	id := p.ID
	days, err := st.ListProgramDays(ctx, id)
	if err != nil {
		return Program{}, err
	}
	exercises, err := st.ListProgramDayExercises(ctx, id)
	if err != nil {
		return Program{}, err
	}
	tagRows, err := st.ListProgramDayTags(ctx, id)
	if err != nil {
		return Program{}, err
	}
	tags := map[uuid.UUID][]Tag{}
	for _, t := range tagRows {
		tags[t.ProgramDayExerciseID] = append(tags[t.ProgramDayExerciseID], Tag{ID: t.TagID, Slug: t.Slug, Name: t.Name, Category: t.Category})
	}
	out := Program{ID: p.ID, Name: p.Name, Description: p.Description, IsTemplate: p.IsTemplate, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, Days: make([]Day, 0, len(days))}
	byDay := make(map[uuid.UUID]int, len(days))
	for _, d := range days {
		byDay[d.ID] = len(out.Days)
		out.Days = append(out.Days, Day{ID: d.ID, Name: d.Name, Position: d.Position, Exercises: []Exercise{}})
	}
	for _, e := range exercises {
		i, ok := byDay[e.ProgramDayID]
		if !ok {
			continue
		}
		t := tags[e.ID]
		if t == nil {
			t = []Tag{}
		}
		out.Days[i].Exercises = append(out.Days[i].Exercises, Exercise{
			ID: e.ID, ExerciseID: e.ExerciseID, ExerciseName: e.ExerciseName, ExerciseSlug: e.ExerciseSlug, Kind: e.Kind, Position: e.Position,
			VariantKey: e.VariantKey, TargetSets: e.TargetSets, RepMin: e.RepMin, RepMax: e.RepMax, Notes: e.Notes, Tags: t,
		})
	}
	return out, nil
}

// TemplateSummary is a template in a list.
type TemplateSummary struct {
	ID            uuid.UUID
	Name          string
	Description   *string
	Mine          bool
	DayCount      int64
	ExerciseCount int64
}

// Templates lists the splits admins offer, in the order they were made.
func (s *Service) Templates(ctx context.Context, user uuid.UUID) ([]TemplateSummary, error) {
	rows, err := s.store.ListTemplates(ctx, user)
	if err != nil {
		return nil, err
	}
	out := make([]TemplateSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, TemplateSummary(r))
	}
	return out, nil
}

// Template is one template with its days and exercises, readable by everyone.
func (s *Service) Template(ctx context.Context, id uuid.UUID) (Program, error) {
	row, err := s.store.GetTemplate(ctx, id)
	if err != nil {
		return Program{}, notFound(err)
	}
	return fill(ctx, s.store, db.GetProgramRow(row))
}

// CreateTemplate starts an empty template. Only admins make them; they are edited like any split by their owner.
func (s *Service) CreateTemplate(ctx context.Context, user uuid.UUID, templateName string, description *string) (Program, error) {
	role, err := s.store.ProgramUserRole(ctx, user)
	if err != nil {
		return Program{}, notFound(err)
	}
	if role != db.UserRoleAdmin {
		return Program{}, domain.Forbidden("forbidden", "only admins can make templates")
	}
	n, err := name("name", templateName, maxProgramName)
	if err != nil {
		return Program{}, err
	}
	d, err := text("description", description, maxDescription)
	if err != nil {
		return Program{}, err
	}
	id, err := s.store.InsertTemplate(ctx, db.InsertTemplateParams{UserID: user, Name: n, Description: d})
	if err != nil {
		return Program{}, err
	}
	return load(ctx, s.store, user, id)
}

// UseTemplate copies a template into the caller's account as an ordinary split, and follows it when asked. An
// exercise the caller cannot use (a retired one resolves to its replacement) is left out. Later changes to the
// template never reach the copy.
func (s *Service) UseTemplate(ctx context.Context, user, templateID uuid.UUID, follow bool) (Program, error) {
	return s.copySplit(ctx, user, follow, func(st Store) (db.GetProgramRow, error) {
		row, err := st.GetTemplate(ctx, templateID)
		return db.GetProgramRow(row), notFound(err)
	})
}

// ActiveOf is the split someone is following, as another person may see it: the caller has to have been allowed
// to see that person first. It answers not found when they follow none.
func (s *Service) ActiveOf(ctx context.Context, owner uuid.UUID) (Program, error) {
	id, err := s.store.ActiveProgramID(ctx, owner)
	if err != nil {
		return Program{}, notFound(err)
	}
	return load(ctx, s.store, owner, id)
}

// CopyActive copies the split someone else is following into the caller's account; the caller has to have been
// allowed to see that person first. What the caller cannot use (the other person's own exercises) is left out.
func (s *Service) CopyActive(ctx context.Context, user, owner uuid.UUID, follow bool) (Program, error) {
	return s.copySplit(ctx, user, follow, func(st Store) (db.GetProgramRow, error) {
		id, err := st.ActiveProgramID(ctx, owner)
		if err != nil {
			return db.GetProgramRow{}, notFound(err)
		}
		row, err := st.GetProgram(ctx, db.GetProgramParams{ID: id, UserID: owner})
		return row, notFound(err)
	})
}

// copySplit makes the caller's own copy of the split `source` finds, inside one transaction.
func (s *Service) copySplit(ctx context.Context, user uuid.UUID, follow bool, source func(Store) (db.GetProgramRow, error)) (Program, error) {
	var id uuid.UUID
	err := s.tx(ctx, func(st Store) error {
		tpl, err := source(st)
		if err != nil {
			return err
		}
		templateID := tpl.ID
		count, err := st.CountPrograms(ctx, user)
		if err != nil {
			return err
		}
		if count >= maxPrograms {
			return domain.Conflict("too_many_programs", "you have as many splits as you can keep: delete one first")
		}
		days, err := st.ListProgramDays(ctx, templateID)
		if err != nil {
			return err
		}
		exercises, err := st.ListProgramDayExercises(ctx, templateID)
		if err != nil {
			return err
		}
		tagRows, err := st.ListProgramDayTags(ctx, templateID)
		if err != nil {
			return err
		}
		tags := map[uuid.UUID][]uuid.UUID{}
		for _, t := range tagRows {
			tags[t.ProgramDayExerciseID] = append(tags[t.ProgramDayExerciseID], t.TagID)
		}
		id, err = st.InsertProgramCopy(ctx, db.InsertProgramCopyParams{
			UserID: user, Name: tpl.Name, Description: tpl.Description, ForkedFromID: uuid.NullUUID{UUID: templateID, Valid: true},
		})
		if err != nil {
			return err
		}
		newDay := make(map[uuid.UUID]uuid.UUID, len(days))
		for _, d := range days {
			newDay[d.ID], err = st.InsertProgramDay(ctx, db.InsertProgramDayParams{ProgramID: id, Name: d.Name, Position: d.Position})
			if err != nil {
				return err
			}
		}
		position := map[uuid.UUID]int32{}
		for _, e := range exercises {
			day, ok := newDay[e.ProgramDayID]
			if !ok {
				continue
			}
			exerciseID, err := st.ResolveWorkoutExercise(ctx, db.ResolveWorkoutExerciseParams{ID: e.ExerciseID, UserID: user})
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			position[day]++
			copyID, err := st.InsertProgramDayExercise(ctx, db.InsertProgramDayExerciseParams{
				ProgramDayID: day, ExerciseID: exerciseID, Position: position[day],
				TargetSets: e.TargetSets, RepMin: e.RepMin, RepMax: e.RepMax, Notes: e.Notes,
			})
			if err != nil {
				return err
			}
			tagIDs := tags[e.ID]
			if tagIDs == nil {
				tagIDs = []uuid.UUID{}
			}
			if err := st.InsertProgramDayExerciseTags(ctx, db.InsertProgramDayExerciseTagsParams{ProgramDayExerciseID: copyID, TagIds: tagIDs}); err != nil {
				return err
			}
		}
		if follow {
			if err := st.EndUserEnrollments(ctx, user); err != nil {
				return err
			}
			return st.InsertEnrollment(ctx, db.InsertEnrollmentParams{UserID: user, ProgramID: id})
		}
		return nil
	})
	if err != nil {
		return Program{}, err
	}
	return load(ctx, s.store, user, id)
}
