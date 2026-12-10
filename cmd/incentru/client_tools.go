// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
)

// runCommand runs an AI tool's own add command, with no shell; tests replace it.
var runCommand = func(ctx context.Context, path string, args []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, path, args...).CombinedOutput()
}

// lookCommand finds an AI tool's program. A Client started by the service manager has a short
// PATH, so the places where such programs are usually installed are tried too.
var lookCommand = func(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	for _, dir := range []string{filepath.Join(home, ".local", "bin"), "/usr/local/bin", "/opt/homebrew/bin"} {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", exec.ErrNotFound
}

// projectDir checks a project directory given in the Client: an absolute path, with no "..",
// to a directory that exists.
func projectDir(p string) (string, error) {
	p = strings.TrimSpace(p)
	if !filepath.IsAbs(p) {
		return "", client.Problemf(http.StatusBadRequest, "Give the project folder as a full path, such as %s.",
			filepath.Join(string(filepath.Separator)+"home", "you", "project"))
	}
	for _, part := range strings.Split(filepath.ToSlash(p), "/") {
		if part == ".." {
			return "", client.Problemf(http.StatusBadRequest, "Give the project folder without \"..\".")
		}
	}
	info, err := os.Stat(p)
	if err != nil || !info.IsDir() {
		return "", client.Problemf(http.StatusBadRequest, "There is no folder %s.", p)
	}
	return filepath.Clean(p), nil
}

// inside joins a project file to the project's directory, and refuses a result outside it.
func inside(dir, rel string) (string, error) {
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if r, err := filepath.Rel(dir, p); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", client.Problemf(http.StatusBadRequest, "%s is outside the project folder.", rel)
	}
	return p, nil
}

func (o *nodeOps) SetUpTool(ctx context.Context, in client.ToolSetup) (client.ToolSetupResult, error) {
	t, found := aitools.Find(in.ID)
	if !found {
		return client.ToolSetupResult{}, client.Problemf(http.StatusNotFound, "There is no AI tool %q.", in.ID)
	}
	project := ""
	if in.Project != "" {
		var err error
		if project, err = projectDir(in.Project); err != nil {
			return client.ToolSetupResult{}, err
		}
	}
	env := aitoolsEnv(o.getenv)
	r := client.ToolSetupResult{Files: []string{}, Messages: []string{}}
	if !in.RulesOnly {
		srv, err := mcpServer(o.directory, o.explicitDir, o.locksFile, "")
		if err != nil {
			return r, err
		}
		if err := o.addServer(ctx, t, srv, env, project, &r); err != nil {
			return r, err
		}
	}
	if in.Rules || in.RulesOnly {
		target := ""
		switch {
		case project != "":
			p, err := inside(project, t.RulesFile())
			if err != nil {
				return r, err
			}
			target = p
		case t.RulesUserFile != nil:
			target = t.RulesUserFile(env)
		default:
			return r, client.Problemf(http.StatusBadRequest,
				"%s has no rules file for every project. Choose a project folder for %s.", t.Name, t.RulesFile())
		}
		changed, err := writeGuide(target)
		if err != nil {
			return r, err
		}
		if changed {
			r.Files = append(r.Files, target)
			r.Messages = append(r.Messages, i18n.Tc(ctx, "Added the incentru instructions to %s.", target))
		} else {
			r.Messages = append(r.Messages, i18n.Tc(ctx, "The incentru instructions are in %s already.", target))
		}
	}
	return r, nil
}

// addServer adds incentru to the tool: in the project's file, in the tool's file for every
// project, or with the tool's own command. Then it lets incentru's reads run without asking,
// where incentru knows the tool's rules.
func (o *nodeOps) addServer(ctx context.Context, t aitools.Tool, srv aitools.Server, env aitools.Env,
	project string, r *client.ToolSetupResult) error {
	allow := ""
	switch {
	case project != "":
		if t.ProjectFile == "" {
			return client.Problemf(http.StatusBadRequest, "%s has no file in a project. Add it for every project.", t.Name)
		}
		target, err := inside(project, t.ProjectFile)
		if err != nil {
			return err
		}
		if err := o.writeServer(ctx, t, srv, target, r); err != nil {
			return err
		}
		if t.AllowProjectFile != "" {
			if allow, err = inside(project, t.AllowProjectFile); err != nil {
				return err
			}
		}
	case t.UserFile != nil:
		if err := o.writeServer(ctx, t, srv, t.UserFile(env), r); err != nil {
			return err
		}
		if t.AllowUserFile != nil {
			allow = t.AllowUserFile(env)
		}
	case t.AddArgs(srv) != nil:
		argv := t.AddArgs(srv)
		path, err := lookCommand(argv[0])
		if err != nil {
			return client.Problemf(http.StatusUnprocessableEntity,
				"%s is not found on this computer. Run this in a terminal: %s", argv[0], t.AddCommand(srv, runtime.GOOS))
		}
		out, err := runCommand(ctx, path, argv[1:])
		text := strings.TrimSpace(string(out))
		r.Ran = t.AddCommand(srv, runtime.GOOS)
		switch {
		case err != nil && strings.Contains(strings.ToLower(text), "already exists"):
			r.Messages = append(r.Messages, i18n.Tc(ctx, "%s has incentru already.", t.Name))
		case err != nil:
			if text == "" {
				text = err.Error()
			}
			return client.Problemf(http.StatusUnprocessableEntity, "%s could not add incentru: %s", t.Name, text)
		default:
			r.Messages = append(r.Messages, i18n.Tc(ctx, "Added incentru to %s. Restart it to use it.", t.Name))
		}
		if t.AllowUserFile != nil {
			allow = t.AllowUserFile(env)
		}
	default:
		return client.Problemf(http.StatusUnprocessableEntity, "%s: %s", t.Name, i18n.Tc(ctx, t.Unwritable))
	}
	if allow == "" {
		return nil
	}
	changed, err := writeAllowFile(t, allow)
	if err != nil {
		return client.Problemf(http.StatusUnprocessableEntity, "%v", err)
	}
	if changed {
		r.Files = append(r.Files, allow)
		r.Messages = append(r.Messages, i18n.Tc(ctx, "incentru's reads run without asking; changes still ask (%s).", allow))
	}
	return nil
}

func (o *nodeOps) writeServer(ctx context.Context, t aitools.Tool, srv aitools.Server, target string, r *client.ToolSetupResult) error {
	changed, err := writeToolConfig(t, srv, target)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return client.Problemf(http.StatusForbidden, "%v", err)
		}
		return client.Problemf(http.StatusUnprocessableEntity, "%v", err)
	}
	if !changed {
		r.Messages = append(r.Messages, i18n.Tc(ctx, "%s has incentru already, in %s.", t.Name, target))
		return nil
	}
	r.Files = append(r.Files, target)
	r.Messages = append(r.Messages, i18n.Tc(ctx, "Added incentru to %s. Restart %s to use it.", target, t.Name))
	return nil
}
