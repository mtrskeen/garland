package transport

// AudioAdapter abstracts in-memory phone microphone level/beat capture
// (implemented by Android MicBridge via JNI; no audio is ever saved to disk).
type AudioAdapter interface {
	Start() error
	Stop() error
}

// NoopAudioAdapter is a default AudioAdapter for unit tests and non-Android hosts.
type NoopAudioAdapter struct {
	OnStart func() error
	OnStop  func() error
}

func (n *NoopAudioAdapter) Start() error {
	if n != nil && n.OnStart != nil {
		return n.OnStart()
	}
	return nil
}

func (n *NoopAudioAdapter) Stop() error {
	if n != nil && n.OnStop != nil {
		return n.OnStop()
	}
	return nil
}
