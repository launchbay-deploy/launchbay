package queue

import (
	"launchbay/ent"
	"launchbay/internal/agentmsg"
	"launchbay/internal/dto"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The agent acts on the message it receives, not on the job config stored
// with the agent job, so a setting the step type makes has to reach the
// message. These build it the way the worker sends it.

func kubernetesPodStepType(spec map[string]interface{}) *ent.StepTypeRegistry {
	return &ent.StepTypeRegistry{Type: string(dto.StepTypeRunKubernetesPodV1), Spec: spec}
}

func TestBuildAgentJobConfig_KubernetesPodCarriesSkipPodDeletion(t *testing.T) {
	for _, setting := range []string{"Never", "Always", "OnFailure"} {
		t.Run(setting, func(t *testing.T) {
			jobType, jobConfigMap, jobConfig, err := buildAgentJobConfig(kubernetesPodStepType(map[string]interface{}{
				"podSpec":         map[string]interface{}{"containers": []interface{}{}},
				"skipPodDeletion": setting,
			}), map[string]interface{}{})
			require.NoError(t, err)

			assert.Equal(t, agentmsg.JobTypeKubernetesPod, jobType)
			k8s, ok := jobConfig.(agentmsg.KubernetesPodJobConfig)
			require.True(t, ok, "got %T", jobConfig)
			assert.Equal(t, setting, k8s.SkipPodDeletion)
			assert.Equal(t, setting, jobConfigMap["skipPodDeletion"])
		})
	}
}

func TestBuildAgentJobConfig_KubernetesPodWithoutSkipPodDeletionDeletesThePod(t *testing.T) {
	_, _, jobConfig, err := buildAgentJobConfig(kubernetesPodStepType(map[string]interface{}{
		"podSpec": map[string]interface{}{},
	}), map[string]interface{}{})
	require.NoError(t, err)

	k8s, ok := jobConfig.(agentmsg.KubernetesPodJobConfig)
	require.True(t, ok, "got %T", jobConfig)
	assert.Empty(t, k8s.SkipPodDeletion)
}

func TestBuildAgentJobConfig_Docker(t *testing.T) {
	jobType, _, jobConfig, err := buildAgentJobConfig(&ent.StepTypeRegistry{
		Type: string(dto.StepTypeRunDockerContainerV1),
		Spec: map[string]interface{}{"dockerImage": "alpine"},
	}, map[string]interface{}{})
	require.NoError(t, err)

	assert.Equal(t, agentmsg.JobTypeDocker, jobType)
	docker, ok := jobConfig.(agentmsg.DockerJobConfig)
	require.True(t, ok, "got %T", jobConfig)
	assert.Equal(t, "alpine", docker.Image)
}

func TestBuildAgentJobConfig_UnsupportedImplementation(t *testing.T) {
	_, _, _, err := buildAgentJobConfig(&ent.StepTypeRegistry{Type: "Nope"}, map[string]interface{}{})
	assert.ErrorContains(t, err, "unsupported step type implementation")
}
