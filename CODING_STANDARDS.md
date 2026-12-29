# Coding standards

These are the judgement calls a reviewer checks in every change. Rules a tool already enforces live
in that tool, such as `golangci-lint`, and are not repeated here.

## Terraform behavior

### Read reports what the server has

`Read` sets every attribute from the server's answer. Copying a value from the previous state hides
changes made outside Terraform. Write-only arguments are the exception, because Terraform doesn't
store them.

An object that is gone is not an error. `Read` calls `resp.State.RemoveResource`, so the next plan
creates it again, and `Delete` succeeds when there is nothing left to delete.

### Equal values don't show up as changes

The server may write a value in another form than the user did: a zone name with a trailing dot, or
an IPv6 network in its shortest form. An attribute like that uses a custom type with semantic
equality, so the plan stays empty and the state keeps what the user wrote. Look in
`terraform-plugin-framework-nettypes` before writing one.

### Null, unknown and empty are different

`ValueString()` returns `""` for a null and for an unknown value. Check `IsNull` and `IsUnknown`
before using a value that can be either, so that an attribute the user left out isn't sent as an
empty string. Validators and plan modifiers also run while values are still unknown, and leave those
alone.

### Mistakes are caught when planning

A value the server is known to refuse fails in a validator, with a message that says what is
accepted. An apply that fails halfway leaves some resources changed and others not.

### Errors say what to do next

The reader of a failed CI run often has no access to the server. A diagnostic's summary names the
operation and the object, and its detail carries the server's own message, unchanged. When one
attribute caused the failure, use `AddAttributeError`, so that Terraform points at its line.

```go
resp.Diagnostics.AddAttributeError(
	path.Root("name"),
	"Stub zone not created",
	err.Error(),
)
```

### Secrets stay out of state, plans and logs

A secret argument is write-only where the resource allows it, and `Sensitive` everywhere else. The
`Authorization` header and the client's private key are never logged or put in an error, not even at
trace level. A resource or setting that handles a secret has a test that looks for its value in the
state, the plan and the logs.

### Descriptions are written for people who write Terraform

`MarkdownDescription` feeds the generated documentation. It says what the attribute means to someone
writing a configuration: purpose, units, format, accepted values and default. It doesn't say how the
provider sends, stores or validates it.

## Talking to unbound-manager

### The OpenAPI specification is the contract

The client follows the specification of
[unbound-manager](https://github.com/gringolito/unbound-manager), and so does the test server. When
the service behaves differently from it, one of the two gets fixed. Don't work around the difference
in the provider.

### Failures are told apart by what the API defines

Branch on the status and the error fields the specification defines, and not on message text. The
client turns the failures a caller has to handle into sentinel or typed errors, such as
`ErrNotFound`.

## Tests

### The expected value is independent of the code under test

A test's expected value comes from somewhere other than the code it checks: a literal, data the test
wrote itself, or a recorded response. If both sides of an assertion come from the same production
function, such as a request body compared with the output of the encoder that built it, the test
passes whatever that function does.

### Acceptance tests look at the server

State only shows what the provider believes. After a create or an update, a test also reads the
object from the server and compares it with literals. After a destroy, it checks that the object is
gone.

Every resource has acceptance tests for create, update, import, destroy, and a change made outside
Terraform. The last one plans before it applies, and expects the change in the plan.

### Parallel tests don't share server objects

Tests that run in parallel use their own zones and networks. A test that changes something the whole
resolver shares, such as a server option, doesn't run in parallel with others on that resolver.

### Tests run with the race detector

The everyday test command is `go test -race ./...`, on a developer's machine and in CI. Keep the
tests that need no server fast enough for that.

### Moved tests keep their assertions

When code moves, its tests move with it and keep every assertion. They can be strengthened in the
same change. Dropping or loosening an assertion needs a reason in the pull request. Compare the old
and new tests of moved code.

### Assert the whole list

When a result carries a list, such as the addresses of a stub zone or a set of diagnostics, assert
its length and every entry, not only the first. A test that only checks the first entry lets a
duplicate through.

### Cases that share a body share a table

When several cases run the same steps on different inputs, write them as a table and run each row
with `t.Run` under a name that says what the case covers. A failure then names its case, and a new
case is one more row. Cases whose setup or assertions differ stay separate tests.

### Fakes are written by hand

A test double is a small hand-written type that satisfies the consumer's interface. Do not add mock
generators or BDD frameworks: a generated mock pins the calls the code makes rather than what it
does, and a test should read as plain Go.

### Tests wait on events, not on time

A test does not sleep to give a goroutine time to run. That passes on a fast machine and flakes on a
slow one. Wait on the event itself: a channel, `require.Eventually` on a condition, or a helper that
polls for the state the test expects. Code whose behavior depends on timers or timeouts is tested
inside `testing/synctest`, whose fake clock makes the wait instant and exact.

```go
func TestTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		synctest.Sleep(2 * time.Second) // instant: advances the fake clock, then waits for it to settle
		require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
	})
}
```

HTTP code tested this way talks to `httptest.NewTestServer`, which runs in memory. A real socket
keeps the fake clock from advancing.

### Large fixtures live in `testdata`

Recorded responses, golden outputs and other inputs too large to read inline go in a `testdata`
directory next to the test. The Go tool ignores that directory when it builds packages.

### Assertion helpers call `t.Helper()`

A helper that can fail the test calls `t.Helper()`, so the failure points at the line that called it
rather than at a line inside the helper.

### No forwarding-only helpers

A test helper that only calls `t.Helper()` and passes its arguments to another helper adds a name
and nothing else.

## Go code

### Clear beats clever

Write the version a reader follows on the first pass. Handle errors and edge cases first and return,
so the main path runs down the left margin with no `else`. A function whose control flow needs a
second reading needs rewriting.

```go
func loadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("config: read %s: %w", path, err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("config: parse %s: %w", path, err)
	}

	return cfg, nil
}
```

### Code has to be needed

Before writing something new, stop at the first of these that solves the problem: leaving it out,
code already in this repository, the standard library, the Go toolchain or the platform, a module
already in `go.mod`. Write what remains in its smallest form, without a factory for one type or a
setting that nobody changes.

This shortens the solution and leaves the checks alone. Validation of outside input, error handling,
cleanup and tests stay.

When the small version has a known limit, a comment says so where the limit is:

```go
// yagni: fetches the whole list to find one entry; look it up by name if refreshes get slow.
```

### Fixes go where every caller passes

A bug report names one path to the problem. Look at every caller of the function before changing it.
One fix in the shared code also covers the callers nobody reported, which a guard at the reported
call site doesn't.

### Packages are flat and named for what they do

`main.go` sits at the root, next to `client/` and `provider/`. There is no `internal/`, because the
provider is a program and not a library. A new package sits one level deep, has a purpose that fits
in one sentence, and doesn't know who calls it. Layers such as `service/` and catch-alls such as
`utils/` don't qualify. Imports point one way: `provider` imports `client`, and nothing imports
`provider` except `main`.

When a package is split, state moves together with the mutex that guards it and the tests that cover
it. If the new package can't be tested on its own, the split isn't finished.
Tests can't import `package main`, so it holds only the code that starts the program.

### The client knows nothing about Terraform

`client` speaks the server's protocol with plain Go types and returns errors. `provider` converts
between those types and Terraform's, and turns errors into diagnostics. `depguard` stops the client
from importing the framework; review checks that protocol details, such as paths and status codes,
don't leak the other way.

### Zero values are ready to use

Prefer types whose zero value works without a constructor, as `sync.Mutex` and `bytes.Buffer` do.
Callers then declare and use them without setup code that can be forgotten.

```go
type Counter struct {
	mu    sync.Mutex
	count int
}

func (c *Counter) Inc() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.count++
}
```

### Interfaces are found, not planned

Start with concrete types. An interface appears when a consumer has to accept more than one
implementation, a test fake included, and the consumer declares it with only the methods it calls. A
function accepts the narrowest interface it needs, such as `io.Reader` rather than `*os.File`, and
returns a concrete type, so callers keep every method without a type assertion.

### Generics remove repeated algorithms

Use a type parameter when the same algorithm runs over several concrete types, with a constraint
that states what the algorithm needs: `comparable` for map keys and equality, `cmp.Ordered` for
ordering. Polymorphism is the job of a small interface, so do not build generic repositories,
services or base types. `any` as a constraint means the algorithm needs nothing from the type, not
that the type is still undecided. Write the concrete version first and generalize once the same
logic repeats across three types.

```go
// Good: one algorithm, any ordered type.
func Clamp[T cmp.Ordered](v, lo, hi T) T {
	return min(max(v, lo), hi)
}

// Bad: generics standing in for polymorphism.
type Repository[T any] interface {
	Find(ctx context.Context, id string) (T, error)
	Save(ctx context.Context, entity T) error
}
```

### The standard library comes before a dependency

Before adding a module or writing a helper, check the standard library. `slices`, `maps`, `cmp`,
`iter` and `errors.Join` cover most of what older code pulled in packages for: `cmp.Or` applies a
default, `slices.Sorted(maps.Keys(m))` returns sorted keys, and `errors.Join` replaces `multierr`.
`modernize` flags some hand-written versions; review catches the rest. A new third-party module
needs a reason in the pull request that the standard library does not cover.

```go
cfg.Timeout = cmp.Or(cfg.Timeout, 30*time.Second)
keys := slices.Sorted(maps.Keys(zones))
err := errors.Join(errs...)
```

### Optional settings are functional options

A constructor takes what it requires as parameters and everything optional as `Option` functions,
and sets the defaults itself before applying them.

```go
type Option func(*Client)

func WithUserAgent(ua string) Option {
	return func(c *Client) { c.userAgent = ua }
}

func NewClient(opts ...Option) *Client {
	c := &Client{userAgent: DefaultUserAgent}
	for _, opt := range opts {
		opt(c)
	}

	return c
}
```

### Dependencies are passed in, not reached for

Packages keep no package-level mutable state. The provider's `Configure` builds the client from the
configuration and hands it to resources and data sources. Two provider instances, such as aliases
for two servers, can then run in one process, and so can parallel tests.

### Names don't stutter or say Get

A name does not repeat its package: `client.StubZone`, not `client.ClientStubZone`. Go names carry
no `Get` prefix. A method that returns a field is named after the field, `Name()` rather than
`GetName()`. A lookup that can come back empty says so with `Find`, and returns a sentinel error
such as `ErrNotFound` when there is no match.

## Errors and logging

### Wrapped errors say what was being done

Wrap an error with the operation that failed and the values that identify it:
`client: create stub zone %s: %w`. The chain of wraps reads as the path to the failure, so it needs
no stack trace. When a caller has to branch on a failure, return a sentinel or typed error it can
match with `errors.Is` or `errors.AsType`.

Declare a sentinel once, at package level, and return that value or wrap it with `%w`. A caller
can't match an `errors.New` written at the return site.

### Return errors, and report them once

An error becomes a diagnostic once, in the resource, data source or provider method that Terraform
called. Code below that returns it.

### Logs are for whoever debugs the provider

Terraform hides provider logs unless someone asks for them with `TF_LOG`, so anything the user has
to know is a diagnostic. Log each request to the server at Debug, with what identifies it and how it
ended. Fields shared by a run of entries go on the context with `tflog.SetField`.

## Concurrency

### Requests stop when Terraform does

Every call to the server takes the `ctx` Terraform passed in, so that an interrupted run stops
waiting. The HTTP client also sets a timeout; `http.DefaultClient` has none.

### Every goroutine has a way to stop

Before starting a goroutine, know what ends it, usually a canceled `context.Context` or a closed
channel.

### Parallel work has a limit

Work that fans out over a list uses `errgroup` with `SetLimit`, which bounds it and returns the
first error. Don't write a worker pool or a semaphore for it.

### Channels move data, mutexes guard it

When data passes from one goroutine to another, hand it over on a channel so one goroutine owns it
at a time. A mutex is for state that stays in one place and is reached from several goroutines.

## Documentation

### Examples are configurations that work

The files under `examples/` are published in the documentation, and people copy them. Every resource
and data source has one that applies as written, apart from addresses and credentials.

### Markdown wraps at 100 columns

Prose in Markdown files wraps at 100 characters. A reviewer then reads the text without scrolling
sideways, and a diff marks the lines that changed instead of a whole paragraph. A list item's
continuation lines are indented to its text. Code blocks, table rows, headings and URLs are exempt
from this limit, because a break changes how they render. When a change edits a paragraph that is
still one long line, rewrap that paragraph.
