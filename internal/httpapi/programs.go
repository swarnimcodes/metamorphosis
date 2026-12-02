package httpapi

import (
	"context"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/smarniw/metamorphosis/internal/db"
	"github.com/smarniw/metamorphosis/internal/domain"
	"github.com/smarniw/metamorphosis/internal/httpapi/gen"
	"github.com/smarniw/metamorphosis/internal/program"
)

// programsAPI holds the handlers of the programs (splits) operations in api/openapi.yaml.
type programsAPI struct{ svc *program.Service }

func newProgramsAPI(d Deps, q *db.Queries) programsAPI {
	return programsAPI{svc: program.NewService(q, func(ctx context.Context, fn func(*db.Queries) error) error {
		return db.InTx(ctx, d.DB, fn)
	})}
}

func programWire(p program.Program) gen.Program {
	days := make([]gen.ProgramDay, 0, len(p.Days))
	for _, d := range p.Days {
		exs := make([]gen.ProgramExercise, 0, len(d.Exercises))
		for _, e := range d.Exercises {
			tags := make([]gen.ProgramTag, 0, len(e.Tags))
			for _, t := range e.Tags {
				tags = append(tags, gen.ProgramTag{Id: t.ID, Slug: t.Slug, Name: t.Name, Category: t.Category})
			}
			exs = append(exs, gen.ProgramExercise{
				Id: e.ID, ExerciseId: e.ExerciseID, ExerciseName: e.ExerciseName, Kind: e.Kind, Position: e.Position,
				VariantKey: e.VariantKey, TargetSets: e.TargetSets, RepMin: e.RepMin, RepMax: e.RepMax, Notes: e.Notes, Tags: tags,
			})
		}
		days = append(days, gen.ProgramDay{Id: d.ID, Name: d.Name, Position: d.Position, Exercises: exs})
	}
	return gen.Program{
		Id: p.ID, Name: p.Name, Description: p.Description, IsTemplate: p.IsTemplate, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, Days: days,
	}
}

func (a programsAPI) ListPrograms(ctx context.Context, _ gen.ListProgramsRequestObject) (gen.ListProgramsResponseObject, error) {
	rows, err := a.svc.List(ctx, userFrom(ctx))
	if err != nil {
		return nil, err
	}
	out := make(gen.ListPrograms200JSONResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, gen.ProgramSummary{
			Id: r.ID, Name: r.Name, Description: r.Description, UpdatedAt: r.UpdatedAt, Active: r.Active, DayCount: r.DayCount, ExerciseCount: r.ExerciseCount,
		})
	}
	return out, nil
}

func (a programsAPI) CreateProgram(ctx context.Context, req gen.CreateProgramRequestObject) (gen.CreateProgramResponseObject, error) {
	p, err := a.svc.Create(ctx, userFrom(ctx), req.Body.Name, req.Body.Description)
	if err != nil {
		return nil, err
	}
	return gen.CreateProgram201JSONResponse(programWire(p)), nil
}

func (a programsAPI) GetProgram(ctx context.Context, req gen.GetProgramRequestObject) (gen.GetProgramResponseObject, error) {
	p, err := a.svc.Get(ctx, userFrom(ctx), req.Id)
	if err != nil {
		return nil, err
	}
	return gen.GetProgram200JSONResponse(programWire(p)), nil
}

func (a programsAPI) UpdateProgram(ctx context.Context, req gen.UpdateProgramRequestObject) (gen.UpdateProgramResponseObject, error) {
	p, err := a.svc.Update(ctx, userFrom(ctx), req.Id, req.Body.Name, req.Body.Description)
	if err != nil {
		return nil, err
	}
	return gen.UpdateProgram200JSONResponse(programWire(p)), nil
}

func (a programsAPI) DeleteProgram(ctx context.Context, req gen.DeleteProgramRequestObject) (gen.DeleteProgramResponseObject, error) {
	if err := a.svc.Delete(ctx, userFrom(ctx), req.Id); err != nil {
		return nil, err
	}
	return gen.DeleteProgram204Response{}, nil
}

func (a programsAPI) AddProgramDay(ctx context.Context, req gen.AddProgramDayRequestObject) (gen.AddProgramDayResponseObject, error) {
	p, err := a.svc.AddDay(ctx, userFrom(ctx), req.Id, req.Body.Name)
	if err != nil {
		return nil, err
	}
	return gen.AddProgramDay201JSONResponse(programWire(p)), nil
}

func (a programsAPI) RenameProgramDay(ctx context.Context, req gen.RenameProgramDayRequestObject) (gen.RenameProgramDayResponseObject, error) {
	p, err := a.svc.RenameDay(ctx, userFrom(ctx), req.Id, req.Body.Name)
	if err != nil {
		return nil, err
	}
	return gen.RenameProgramDay200JSONResponse(programWire(p)), nil
}

func (a programsAPI) DeleteProgramDay(ctx context.Context, req gen.DeleteProgramDayRequestObject) (gen.DeleteProgramDayResponseObject, error) {
	p, err := a.svc.DeleteDay(ctx, userFrom(ctx), req.Id)
	if err != nil {
		return nil, err
	}
	return gen.DeleteProgramDay200JSONResponse(programWire(p)), nil
}

func (a programsAPI) AddProgramExercise(ctx context.Context, req gen.AddProgramExerciseRequestObject) (gen.AddProgramExerciseResponseObject, error) {
	b := req.Body
	in := program.AddExerciseInput{
		ExerciseID: &b.ExerciseId,
		Targets:    program.Targets{TargetSets: b.TargetSets, RepMin: b.RepMin, RepMax: b.RepMax, Notes: b.Notes},
	}
	if b.TagIds != nil {
		in.TagIDs = *b.TagIds
	}
	p, err := a.svc.AddExercise(ctx, userFrom(ctx), req.Id, in)
	if err != nil {
		return nil, err
	}
	return gen.AddProgramExercise201JSONResponse(programWire(p)), nil
}

func (a programsAPI) SetProgramExerciseTargets(ctx context.Context, req gen.SetProgramExerciseTargetsRequestObject) (gen.SetProgramExerciseTargetsResponseObject, error) {
	b := req.Body
	p, err := a.svc.SetTargets(ctx, userFrom(ctx), req.Id, program.Targets{TargetSets: b.TargetSets, RepMin: b.RepMin, RepMax: b.RepMax, Notes: b.Notes})
	if err != nil {
		return nil, err
	}
	return gen.SetProgramExerciseTargets200JSONResponse(programWire(p)), nil
}

func (a programsAPI) DeleteProgramExercise(ctx context.Context, req gen.DeleteProgramExerciseRequestObject) (gen.DeleteProgramExerciseResponseObject, error) {
	p, err := a.svc.DeleteExercise(ctx, userFrom(ctx), req.Id)
	if err != nil {
		return nil, err
	}
	return gen.DeleteProgramExercise200JSONResponse(programWire(p)), nil
}

func (a programsAPI) SetProgramLayout(ctx context.Context, req gen.SetProgramLayoutRequestObject) (gen.SetProgramLayoutResponseObject, error) {
	if req.Body.Days == nil {
		return nil, domain.Invalid("missing field `days`")
	}
	layout := make([]program.DayLayout, 0, len(req.Body.Days))
	for _, d := range req.Body.Days {
		layout = append(layout, program.DayLayout{ID: d.Id, ExerciseIDs: append([]uuid.UUID{}, d.ExerciseIds...)})
	}
	p, err := a.svc.SetLayout(ctx, userFrom(ctx), req.Id, layout)
	if err != nil {
		return nil, err
	}
	return gen.SetProgramLayout200JSONResponse(programWire(p)), nil
}

func (a programsAPI) GetActiveProgram(ctx context.Context, _ gen.GetActiveProgramRequestObject) (gen.GetActiveProgramResponseObject, error) {
	plan, err := a.svc.ActivePlan(ctx, userFrom(ctx))
	if err != nil {
		return nil, err
	}
	out := gen.ActiveProgram{Program: programWire(plan.Program), NextDayId: plan.NextDayID}
	out.Days = make([]struct {
		Id         openapi_types.UUID `json:"id"`
		LastDoneAt *time.Time         `json:"last_done_at"`
	}, 0, len(plan.Days))
	for _, d := range plan.Days {
		out.Days = append(out.Days, struct {
			Id         openapi_types.UUID `json:"id"`
			LastDoneAt *time.Time         `json:"last_done_at"`
		}{Id: d.ID, LastDoneAt: d.LastDoneAt})
	}
	return gen.GetActiveProgram200JSONResponse(out), nil
}

func (a programsAPI) SetProgramActive(ctx context.Context, req gen.SetProgramActiveRequestObject) (gen.SetProgramActiveResponseObject, error) {
	if err := a.svc.Activate(ctx, userFrom(ctx), req.Id); err != nil {
		return nil, err
	}
	return gen.SetProgramActive204Response{}, nil
}

func (a programsAPI) ClearProgramActive(ctx context.Context, req gen.ClearProgramActiveRequestObject) (gen.ClearProgramActiveResponseObject, error) {
	if err := a.svc.Deactivate(ctx, userFrom(ctx), req.Id); err != nil {
		return nil, err
	}
	return gen.ClearProgramActive204Response{}, nil
}

func (a programsAPI) ListSplitTemplates(ctx context.Context, _ gen.ListSplitTemplatesRequestObject) (gen.ListSplitTemplatesResponseObject, error) {
	rows, err := a.svc.Templates(ctx, userFrom(ctx))
	if err != nil {
		return nil, err
	}
	out := make(gen.ListSplitTemplates200JSONResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, gen.SplitTemplateSummary{Id: r.ID, Name: r.Name, Description: r.Description, Mine: r.Mine, DayCount: r.DayCount, ExerciseCount: r.ExerciseCount})
	}
	return out, nil
}

func (a programsAPI) GetSplitTemplate(ctx context.Context, req gen.GetSplitTemplateRequestObject) (gen.GetSplitTemplateResponseObject, error) {
	p, err := a.svc.Template(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return gen.GetSplitTemplate200JSONResponse(programWire(p)), nil
}

func (a programsAPI) UseSplitTemplate(ctx context.Context, req gen.UseSplitTemplateRequestObject) (gen.UseSplitTemplateResponseObject, error) {
	follow := req.Body != nil && req.Body.Follow != nil && *req.Body.Follow
	p, err := a.svc.UseTemplate(ctx, userFrom(ctx), req.Id, follow)
	if err != nil {
		return nil, err
	}
	return gen.UseSplitTemplate201JSONResponse(programWire(p)), nil
}

func (a programsAPI) CreateSplitTemplate(ctx context.Context, req gen.CreateSplitTemplateRequestObject) (gen.CreateSplitTemplateResponseObject, error) {
	p, err := a.svc.CreateTemplate(ctx, userFrom(ctx), req.Body.Name, req.Body.Description)
	if err != nil {
		return nil, err
	}
	return gen.CreateSplitTemplate201JSONResponse(programWire(p)), nil
}
