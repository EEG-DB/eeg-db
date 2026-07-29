package server

import "sync"

type DatabaseLifecycleEventType string

const (
	DatabaseCreated DatabaseLifecycleEventType = "created"
	DatabaseDeleted DatabaseLifecycleEventType = "deleted"
)

type DatabaseLifecycleEvent struct {
	Type DatabaseLifecycleEventType
	Name string
}

// SubscribeDatabaseLifecycle registers a process-local observer. Callbacks run
// synchronously after catalog state changes and outside the server registry
// lock. The returned function removes the observer.
func (s *Server) SubscribeDatabaseLifecycle(listener func(DatabaseLifecycleEvent)) func() {
	if s == nil || listener == nil {
		return func() {}
	}
	s.lifecycleMu.Lock()
	s.nextLifecycleListener++
	id := s.nextLifecycleListener
	s.lifecycleListeners[id] = listener
	s.lifecycleMu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.lifecycleMu.Lock()
			delete(s.lifecycleListeners, id)
			s.lifecycleMu.Unlock()
		})
	}
}

func (s *Server) notifyDatabaseLifecycle(event DatabaseLifecycleEvent) {
	s.lifecycleMu.RLock()
	listeners := make([]func(DatabaseLifecycleEvent), 0, len(s.lifecycleListeners))
	for _, listener := range s.lifecycleListeners {
		listeners = append(listeners, listener)
	}
	s.lifecycleMu.RUnlock()
	for _, listener := range listeners {
		listener(event)
	}
}
