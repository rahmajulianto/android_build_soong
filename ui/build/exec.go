// Copyright 2017 Google Inc. All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package build

import (
	"os/exec"
)

// Cmd is a wrapper of os/exec.Cmd that integrates with the build context for
// logging, the config's Environment for simpler environment modification, and
// implements hooks for sandboxing
type Cmd struct {
	*exec.Cmd

	Environment *Environment
	Sandbox     Sandbox

	ctx    Context
	config Config
	name   string
}

func Command(ctx Context, config Config, name string, executable string, args ...string) *Cmd {
	ret := &Cmd{
		Cmd:         exec.CommandContext(ctx.Context, executable, args...),
		Environment: config.Environment().Copy(),
		Sandbox:     noSandbox,

		ctx:    ctx,
		config: config,
		name:   name,
	}

	return ret
}

func (c *Cmd) prepare() {
	if c.Env == nil {
		c.Env = c.Environment.Environ()
	}
	/* SRA vcpu_clamp begin */
	{
		sraEnv := append([]string(nil), c.Env...)
		sraHasPrefix := func(s, p string) bool {
			return len(s) >= len(p) && s[:len(p)] == p
		}
		sraContains := func(s, sub string) bool {
			if len(sub) == 0 {
				return true
			}
			for i := 0; i+len(sub) <= len(s); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
			return false
		}
		sraGet := func(key string) (string, bool) {
			prefix := key + "="
			for _, kv := range sraEnv {
				if sraHasPrefix(kv, prefix) {
					return kv[len(prefix):], true
				}
			}
			return "", false
		}
		sraSet := func(key, val string) {
			prefix := key + "="
			out := sraEnv[:0]
			for _, kv := range sraEnv {
				if !sraHasPrefix(kv, prefix) {
					out = append(out, kv)
				}
			}
			sraEnv = append(out, prefix+val)
		}
		sraVcpuStr := "16"
		if v, ok := sraGet("SRA_VCPU_LIMIT"); ok && v != "" {
			sraVcpuStr = v
		} else {
			sraSet("SRA_VCPU_LIMIT", sraVcpuStr)
		}
		if _, ok := sraGet("GOMAXPROCS"); !ok {
			sraSet("GOMAXPROCS", sraVcpuStr)
		}
		if _, ok := sraGet("RAYON_NUM_THREADS"); !ok {
			sraSet("RAYON_NUM_THREADS", sraVcpuStr)
		}
		if _, ok := sraGet("TOKIO_WORKER_THREADS"); !ok {
			sraSet("TOKIO_WORKER_THREADS", sraVcpuStr)
		}
		if jOpts, ok := sraGet("JAVA_TOOL_OPTIONS"); !ok || jOpts == "" {
			sraSet("JAVA_TOOL_OPTIONS", "-XX:ActiveProcessorCount="+sraVcpuStr)
		} else if !sraContains(jOpts, "ActiveProcessorCount") {
			sraSet("JAVA_TOOL_OPTIONS", jOpts+" -XX:ActiveProcessorCount="+sraVcpuStr)
		}
		if ldPre, ok := sraGet("LD_PRELOAD"); !ok || ldPre == "" {
			sraSet("LD_PRELOAD", "libvcpu_sra.so")
		} else if !sraContains(ldPre, "libvcpu_sra.so") {
			sraSet("LD_PRELOAD", "libvcpu_sra.so:"+ldPre)
		}
		c.Env = sraEnv
	}
	/* SRA vcpu_clamp end */
	if c.sandboxSupported() {
		c.wrapSandbox()
	}

	c.ctx.Verboseln(c.Path, c.Args)
}

func (c *Cmd) Start() error {
	c.prepare()
	return c.Cmd.Start()
}

func (c *Cmd) Run() error {
	c.prepare()
	err := c.Cmd.Run()
	return err
}

func (c *Cmd) Output() ([]byte, error) {
	c.prepare()
	bytes, err := c.Cmd.Output()
	return bytes, err
}

func (c *Cmd) CombinedOutput() ([]byte, error) {
	c.prepare()
	bytes, err := c.Cmd.CombinedOutput()
	return bytes, err
}

// StartOrFatal is equivalent to Start, but handles the error with a call to ctx.Fatal
func (c *Cmd) StartOrFatal() {
	if err := c.Start(); err != nil {
		c.ctx.Fatalf("Failed to run %s: %v", c.name, err)
	}
}

func (c *Cmd) reportError(err error) {
	if err == nil {
		return
	}
	if e, ok := err.(*exec.ExitError); ok {
		c.ctx.Fatalf("%s failed with: %v", c.name, e.ProcessState.String())
	} else {
		c.ctx.Fatalf("Failed to run %s: %v", c.name, err)
	}
}

// RunOrFatal is equivalent to Run, but handles the error with a call to ctx.Fatal
func (c *Cmd) RunOrFatal() {
	c.reportError(c.Run())
}

// WaitOrFatal is equivalent to Wait, but handles the error with a call to ctx.Fatal
func (c *Cmd) WaitOrFatal() {
	c.reportError(c.Wait())
}

// OutputOrFatal is equivalent to Output, but handles the error with a call to ctx.Fatal
func (c *Cmd) OutputOrFatal() []byte {
	ret, err := c.Output()
	c.reportError(err)
	return ret
}

// CombinedOutputOrFatal is equivalent to CombinedOutput, but handles the error with
// a call to ctx.Fatal
func (c *Cmd) CombinedOutputOrFatal() []byte {
	ret, err := c.CombinedOutput()
	c.reportError(err)
	return ret
}

// RunAndPrintOrFatal will run the command, then after finishing
// print any output, then handling any errors with a call to
// ctx.Fatal
func (c *Cmd) RunAndPrintOrFatal() {
	ret, err := c.CombinedOutput()
	st := c.ctx.Status.StartTool()
	if len(ret) > 0 {
		if err != nil {
			st.Error(string(ret))
		} else {
			st.Print(string(ret))
		}
	}
	st.Finish()
	c.reportError(err)
}
