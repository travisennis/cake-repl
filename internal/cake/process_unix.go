//go:build !windows

package cake

import "syscall"

func signalGroup(pgid int, sig syscall.Signal) error {
	if pgid <= 0 {
		return nil
	}
	return syscall.Kill(-pgid, sig)
}

func (r *Run) Stop() error {
	return r.signal(syscall.SIGSTOP)
}

func (r *Run) Continue() error {
	return r.signal(syscall.SIGCONT)
}

func (r *Run) signal(sig syscall.Signal) error {
	if r == nil {
		return nil
	}
	pid := int(r.pid.Load())
	if pid <= 0 || r.currentPhase() == processReaped {
		return nil
	}
	return signalGroup(pid, sig)
}

func (s *Serve) Stop() error {
	return s.signal(syscall.SIGSTOP)
}

func (s *Serve) Continue() error {
	return s.signal(syscall.SIGCONT)
}

func (s *Serve) signal(sig syscall.Signal) error {
	if s == nil {
		return nil
	}
	pid := int(s.pid.Load())
	if pid <= 0 || s.currentPhase() == processReaped {
		return nil
	}
	return signalGroup(pid, sig)
}
