---
name: uvm-component
description: Build verification components the UVM way in Go - interfaces, a factory with type and instance overrides, phases, sequences with seeded timing, hand-offs to the scoreboard. Use when writing any new leaf, agent (injector), stand-in, sequence (variant) or fault control, or when moving fetched code into the component model (NEX-VVR-SPEC-001 VVR-MOD-040 to 049).
---

# UVM-style components in Go

Paths are relative to `verification_workspace/`; `../` is the repository root. The rules are
NEX-VVR-SPEC-001 VVR-MOD-040 to 049. This file is the pattern. Build only as much of it as the
current leaf needs (VVR-MOD-048).

## Map

test = one leaf · env = one task module · agent = one injector (driver + monitor + sequencer) ·
sequence = one variant · item = one request, message, ticket or pass · analysis port = hand-off ·
scoreboard = `core.Scoreboard` · config_db = typed `Config` · factory = registry with overrides ·
phases = build, connect, run, check, report.

## Where it lives

`../verification/uvm/` is the base (Level 0, written 2026-12-08): read its
code, not a sketch. Then `agents/<injector>/` and `envs/<task>/`, built leaf by leaf. Build tag
`verification`.

## The base (package `uvm`)

| Need | Use |
|---|---|
| A component | embed `uvm.Base` (`uvm.NewBase(path)`), override the phases you need: `Build(*Config)`, `Connect()`, `Run(ctx)`, `Report()` |
| Judging | only a checker implements `uvm.Checker` (`Check(sb)`); drivers and monitors publish to ports |
| Register | `f.Register(kind, uvm.Normal, ctor)`; variants under their own name; faults with `f.RegisterFault(kind, "<VERIFY_FAULT name>", ctor)` |
| Create | `uvm.CreateAs[MyIface](f, kind, path)`; paths with `uvm.PathOf("l2", "claim", uvm.Indexed("camera", 2), "publisher")` |
| Override | `f.OverrideType(kind, name)`, `f.OverrideInstance(kind, path, name)`, `f.ApplyFault(os.Getenv("VERIFY_FAULT"))` (an unknown name is an error) |
| Hand-off | `uvm.NewPort[T]("H-06")`, or `uvm.NewSecretPort[T]("H-03", run, secretsOf)` for secret hand-offs (registered before delivery) |
| Configuration | `uvm.Config{Leaf, Phase, Seed, Point, Timing, Fault}`; `cfg.SetPart(name, v)` and `uvm.Part[T](cfg, name)`; `cfg.Setup(f)` for `record.json` |
| Run matrix | `uvm.Matrix()` (8 points), `point.Assignment()` (phone to camera) |
| Timing | `uvm.NewTimingPlan(seed, uvm.PhaseA, points)`, `plan.SlotFor(id)`; Phase B is refused until its first leaf builds it |
| Phases | `uvm.Runner{Deadline: d}.Run(ctx, cfg, sb, comps...)` |

## How a leaf looks

1. The test builds a `Config` from the leaf ID, the matrix point, the seed and the timing plan, and
   applies overrides (a fault control is `OverrideType(kind, "<fault name>")`).
2. The env asks the factory for its agents by kind and instance path (`camera[0].enroller`,
   `phone[2].viewer`), connects monitors to hand-off ports, and the scoreboard to the ports.
3. The sequence (variant) produces items; the sequencer releases each item early, on time or late,
   as the timing plan says.
4. Monitors publish what they observe. The scoreboard alone calls `Expect` and `Observe` and decides.
5. The runner runs every phase for every component, in order, and ends on completion or deadline.
6. `record.json` records the configuration, the seed and every factory decision.

## Rules of thumb

- Construct through the factory only. A `&concreteThing{}` in a test or env is a defect.
- One fault = one registered faulty component. No `if fault == …` inside a normal component.
- Timing never lives in a sequence; it comes from the seeded plan.
- Cameras and phones are instances. Four cameras means four instances, not four code paths.
- Fetched code: `IMPORT` stays as is. For `SPLIT`, `MERGE`, `EXTEND`, wrap the earlier bench in an
  adapter registered in the factory. Moving its fault branches into overrides is a behaviour-preserving
  change: prove it with the `format-code` invariants and a rerun.
