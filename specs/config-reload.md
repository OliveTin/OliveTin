# Configuration reload

This spec describes when OliveTin reloads its configuration while running, and how clients can find out whether a reload was accepted.

## What starts a reload

OliveTin reloads its configuration when the base configuration file changes, and when a YAML file in the include directory is created, changed, removed or renamed. Files in the include directory that are not YAML files do not start a reload, so editor swap and temporary files are ignored, except that a file renamed into place under a YAML name does. On Kubernetes, replacing a mounted ConfigMap also starts a reload.

Changes that arrive close together start one reload, not one per change.

The include directory that is watched follows the configuration that is running. When an accepted reload changes the include setting, the old directory stops being watched and the new one is watched instead. A rejected reload does not change which directory is watched.

If the include directory cannot be watched, for example because it does not exist when OliveTin starts or after an accepted reload, a warning is logged, and changes to included files are only loaded when the base configuration file next changes, or when OliveTin restarts.

Only one load runs at a time. A reload started while another load is running waits for it to finish.

## Reload status

OliveTin records each attempt to load its configuration, at startup and on each reload, in memory. It keeps the most recent attempts and the last attempt that was accepted, which may be older than all of the recent attempts. The record starts empty each time OliveTin starts.

Each attempt records:

- A sequence number. The startup load is number 1, and each attempt after it is numbered one more than the attempt that began before it. The numbers do not depend on the server's clock, which can be set back while OliveTin runs, and start again at 1 when OliveTin restarts
- Whether it was the startup load or a reload
- When it started and finished
- Whether it was accepted. A rejected reload leaves the previously accepted configuration running
- Why it was rejected, or why the configuration could only be partly decoded
- Every configuration file it read, in the order they were read, with each file's modification time, a SHA-256 hash of its content and, for a file that could not be loaded, why

A file's modification time is taken just before the file is read. It is a hint, not a guarantee about the content that was loaded. When a file is edited in place, which updates its modification time, while it is being read, the attempt shows the time from before that edit. But a file replaced between the two steps by one with an older modification time shows a time later than its own, and copies and syncs can keep a file's modification time, so only the hash identifies the content that was loaded.

A file's hash is of exactly the bytes that were parsed. Each file is read once, and that content is both hashed and parsed, so the hash always describes the configuration that was loaded, never a later version of the file. This includes the base configuration file at startup, which is read before the startup attempt begins. A file that could not be read has no hash.

A hash identifies content, not a write. A client that has just changed a configuration file can only link an attempt to its own write if no other write could have produced the same bytes. It can make sure of this by adding a random value to what it writes, for example in a YAML comment, which is ignored when the configuration is loaded. With content like that, the client can tell that its change is running when the last accepted attempt lists that file with the hash of the content it wrote, and that its change was rejected when any attempt that was not accepted lists the file with that hash. Without a random value, a rejected attempt with the same hash can have read the same bytes from an earlier write, before the client's write, and rejected them for a reason that has since gone away, so it only shows that the content was rejected at some point.

Each time OliveTin starts, the reload status gets a new instance identifier, so a client can tell that sequence numbers it saw before a restart no longer apply, even when the new run has already reached the same numbers.

An attempt that could not read the file lists it with an error and no hash. A client waiting for its hash treats an attempt like that, which it had not seen before it wrote the file, as a failure to read the file, not as a result for its content. The attempt says why it was rejected. The file says why too when the file itself could not be loaded, but not when every file loaded and the combined configuration could not be decoded.

Because only the most recent attempts are kept, attempts can drop out of the list before a client sees them. A client can tell this has happened when, within one instance, the oldest attempt listed has a sequence number more than one higher than the newest attempt it saw last time. This only shows that some attempts it never saw are gone. One of them may have read the client's change, or none may have, so the client cannot treat it as a result, and writes again instead.

Modification times are only a hint that a change has loaded. Copies and syncs can keep a file's modification time, and edits close together can share one, so an earlier attempt can already list the time a client is waiting for.

A hash lets a reader confirm a guess at a file's exact content, which is one more reason the reload status needs its own policy.

The reload status lists the path and modification time of every configuration file, without the per-action filtering that Diagnostics applies to configuration source files. Reading it therefore needs its own policy, which is off by default for everyone, including users who may view Diagnostics and guests. An operator grants it through the default policy or an access control list policy. A guest who must log in never has it.
