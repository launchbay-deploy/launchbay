package schema

import (
	"launchbay/internal/secretref"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// SatelliteJob holds the schema definition for the SatelliteJob entity.
type SatelliteJob struct {
	ent.Schema
}

// Fields of the SatelliteJob.
func (SatelliteJob) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").
			Unique().
			Immutable(),
		field.UUID("public_id", uuid.UUID{}).
			Default(uuid.New).
			Unique().
			Immutable(),
		field.Int("satellite_id"),
		field.Int("deploy_id"),
		field.Int("deploy_step_id").
			Optional().
			Comment("Link to specific deploy step for external step type execution"),
		field.Int("organization_id"),
		field.String("status").Default("pending"), // pending, running, completed, failed, timeout
		field.Time("assigned_at").Default(time.Now),
		field.Time("started_at").Optional().Nillable(),
		field.Time("completed_at").Optional().Nillable(),
		// Execution configuration (type-specific)
		field.String("job_type").
			Optional().
			Comment("Type of job execution: docker, kubernetes, argo, etc."),
		field.UUID("job_token", uuid.UUID{}).
			Optional().
			Nillable().
			Comment("this job's credential for fetching centralized secret values; minted only when the job has secret tokens"),
		field.Time("job_token_expires_at").
			Optional().
			Nillable().
			Comment("after this the job token is refused even if the job is still running"),
		field.JSON("secret_tokens", map[string]secretref.TokenRef{}).
			Optional().
			Comment("what each placeholder token in job_config stands for: backend, type and key, never a value; this is the set the pull endpoint may serve for this job"),
		field.JSON("job_config", map[string]interface{}{}).
			Optional().
			Comment("Type-specific job configuration (docker image, k8s pod spec, etc.)"),
		// Execution results
		field.Text("result_output").
			Optional().
			Comment("Standard output from job execution"),
		field.Text("result_error").
			Optional().
			Comment("Error message or standard error from job execution"),
	}
}

// Edges of the SatelliteJob.
func (SatelliteJob) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("satellite", Satellite.Type).
			Ref("jobs").
			Field("satellite_id").
			Unique().
			Required(),
		edge.From("deploy", Deploy.Type).
			Ref("satellite_jobs").
			Field("deploy_id").
			Unique().
			Required(),
		edge.From("deploy_step", DeployStep.Type).
			Ref("satellite_jobs").
			Field("deploy_step_id").
			Unique(),
		edge.From("organization", Organization.Type).
			Ref("satellite_jobs").
			Field("organization_id").
			Unique().
			Required(),
	}
}

// Indexes of the SatelliteJob.
func (SatelliteJob) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("satellite_id"),
		index.Fields("deploy_id"),
		index.Fields("status"),
		index.Fields("assigned_at"),
	}
}
