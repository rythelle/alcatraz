package tui

import "testing"

func TestSessionResumeQuitCarriesTheCommand(t *testing.T) {
	a := &App{}
	msg := a.doSessionResumeQuit("cd /w; claude --resume abc")()()
	q, ok := msg.(ShellQuitMsg)
	if !ok {
		t.Fatalf("msg = %#v, want ShellQuitMsg", msg)
	}
	want := PostAction{Kind: "shell-run", Command: "cd /w; claude --resume abc"}
	if q.Post != want {
		t.Errorf("Post = %+v, want %+v", q.Post, want)
	}
}

func TestShellQuitCarriesTheShellAction(t *testing.T) {
	a := &App{ProjectRoot: t.TempDir()}
	q, ok := a.doShellQuit("")()().(ShellQuitMsg)
	if !ok || q.Post.Kind != "shell" {
		t.Fatalf("msg = %#v, want a shell action", q)
	}
}

func TestUpdateKeepsThePostActionAndQuits(t *testing.T) {
	a := &App{}
	post := PostAction{Kind: "shell-run", Command: "claude --continue"}
	_, cmd := a.Update(ShellQuitMsg{Post: post})
	if a.Post != post {
		t.Errorf("a.Post = %+v, want %+v", a.Post, post)
	}
	if cmd == nil {
		t.Error("the program must quit")
	}
}
