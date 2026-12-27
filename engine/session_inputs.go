package engine

import (
	"github.com/abietic/yhc/engine/internal/mediastore"
	"github.com/abietic/yhc/engine/transcript"
)

// Bind all input sidecars and delivery receipts to the same target recorder.
// During restore e.transcript still belongs to the previous session. Defer
// disk edits until the graph interrupt and the recovered decision agree.
func (e *QueryEngine) prepareSessionInputs(
	scope RuntimeInputScope, recorder *transcript.Recorder,
	loaded *transcript.LoadResult, checkpoint *projectGraphCheckpointStore,
) (*RuntimeInputCoordinator, error) {
	path := recorder.Path()
	return NewRuntimeInputCoordinator(RuntimeInputCoordinatorConfig{
		SessionID:                scope.SessionID,
		ThreadID:                 scope.ThreadID,
		AgentID:                  scope.AgentID,
		Path:                     RuntimeInputPersistencePath(path),
		mediaStore:               mediastore.New(path + ".media"),
		DeliveryLookup:           recorder.RuntimeItemDeliveryCoverage,
		QueueOrder:               e.config.RuntimeProfile.SchedulingProvider().InputQueueOrder(),
		Clock:                    e.config.Clock,
		DeferRecoveryPersistence: true,
		graphSource:              &graphResultSource{recorder: recorder, loaded: loaded, checkpoint: checkpoint},
	}, runtimeItemIDsFromLoadedTranscript(loaded))
}
