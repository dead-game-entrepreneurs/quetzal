# Third-party notices

Quetzal benefits from earlier revival projects and public research; credit
belongs to their authors and contributors. This file records the external work
consulted, the code reused, and the Go modules shipped in the image, with their
licenses. Reviewed November 25, 2026; module list updated December 10, 2026.

## PSHome-MultiServer

Thank you to **GitHubProUser67 and the PSHome-MultiServer contributors** for
publishing their Quazal and Eden/edNet work. It was consulted during Quetzal's
TDU research at revision
[`8778e985e4fbbec9ee8f29d007d256dd1df5814f`](https://github.com/GitHubProUser67/PSHome-MultiServer/tree/8778e985e4fbbec9ee8f29d007d256dd1df5814f):
the Lair bootstrap method, the native master/proxy and the challenge-store and
statistics service and model definitions supplied guidance and comparison
points alongside local PS2 executable analysis. The
[TDU source inventory](docs/games/tdu/external-references.md) lists the exact
paths to compare.

That revision is distributed under the **GNU GPL version 3** (license blob
`f288702d2fa16d3cdf0035b15a9fcbc552cd88e7`), the same license as Quetzal. This
review establishes consultation; it does not certify that no implementation
logic was translated or adapted. A focused comparison of the TDU
master/bootstrap/proxy files found shared protocol subject matter and
implementation differences (for example, Quetzal's PS2 master codec treats the
second reply word as a directory IPv4, where the reference names it an
encryption-key setting). Shared protocol names, field layouts and constants do
not settle the question either way; `edNet` names also occur in the original TDU
executable.

## 25tl-rdv and original game documentation

Thank you to **michal-kapala and the 25tl-rdv contributors** for the statistics
FAQ lead and protocol documentation used when researching 25 to Life rankings,
personal-stat rank fields and localized messages, at revision
[`6d10c7469ea12c1028a44e14fceb1fb27c88c5c3`](https://github.com/michal-kapala/25tl-rdv/tree/6d10c7469ea12c1028a44e14fceb1fb27c88c5c3).
Its license is **MIT plus Commons Clause v1.0** (blob
`b03ac5d86abf80c4613fd9f8d0411a38fe2fcb2a`), not plain MIT: it restricts
selling the covered software and related services. It was used as research,
not incorporated as code ([rankings](docs/games/25tolife/rankings.md)).

The original [25 to Life statistics FAQ](https://web.archive.org/web/20071223122600/http://stats.25tolife.com/faq/)
supplied published rating and scoring rules, and the publisher-hosted
[25 to Life](https://support.na.square-enix.com/document/manual/982/25_to_Life_PS2.pdf)
and [Project: Snowblind](https://support.na.square-enix.com/document/manual/1008/Project_Snowblind_PS2.pdf)
manuals player-facing behavior. These are research sources, not permission to
redistribute their documents or game assets.

## The author's own projects

| Source | Use in Quetzal | Note |
| --- | --- | --- |
| The `tdu-server` research workspace | Shared PRUDP, Quazal account, ticket and crypto code and the TDU implementation were adapted and migrated into Quetzal; source headers identify several migrated files. | A predecessor, not a runtime dependency; the external references above apply to it too. |
| [Angelware](https://github.com/dead-game-entrepreneurs/angelware) | Repository and workflow patterns and SNR2 research helpers (`tools/snr2.py`, `ghidra/scripts/ApplySnr2Symbols.java`), whose headers identify the adaptation. | Same author. |

## Go standard library

The binary is built with the Go toolchain and includes the Go standard library,
Copyright 2009 The Go Authors, under a BSD-3-Clause license. The container image
ships that license at `/licenses/Go-LICENSE.txt`, next to this file and the
project's `LICENSE`.

## Go module dependencies

The image contains one statically linked binary, `quetzal`. These modules are
compiled into it, at the versions pinned in `go.mod` (`go version -m`):

| Module | Version | License | Copyright |
| --- | --- | --- | --- |
| github.com/jackc/pgx/v5 | v5.13.0 | MIT | Copyright (c) 2013-2021 Jack Christensen |
| github.com/jackc/pgpassfile | v1.0.0 | MIT | Copyright (c) 2019 Jack Christensen |
| github.com/jackc/pgservicefile | v0.0.0-20240606120523-5a60cdf6a761 | MIT | Copyright (c) 2020 Jack Christensen |
| github.com/jackc/puddle/v2 | v2.2.3 | MIT | Copyright (c) 2018 Jack Christensen |
| golang.org/x/sync | v0.22.0 | BSD-3-Clause, with `PATENTS` grant | Copyright 2009 The Go Authors |
| golang.org/x/text | v0.41.0 | BSD-3-Clause, with `PATENTS` grant | Copyright 2009 The Go Authors |

Tests also use [github.com/santhosh-tekuri/jsonschema/v6](https://github.com/santhosh-tekuri/jsonschema)
v6.0.3 (Apache License 2.0) to validate the stats document against its JSON
Schema. It is not compiled into the image.

### MIT license text

The MIT-licensed modules above use this text with their own copyright line:

Permission is hereby granted, free of charge, to any person obtaining
a copy of this software and associated documentation files (the
"Software"), to deal in the Software without restriction, including
without limitation the rights to use, copy, modify, merge, publish,
distribute, sublicense, and/or sell copies of the Software, and to
permit persons to whom the Software is furnished to do so, subject to
the following conditions:

The above copyright notice and this permission notice shall be
included in all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND,
EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND
NONINFRINGEMENT. IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE
LIABLE FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION
OF CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION
WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.

### BSD-3-Clause license text

The golang.org/x modules above use this text with their copyright line:

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google LLC nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.

### Additional patent grant for golang.org/x modules

The golang.org/x modules ship Google's "Additional IP Rights Grant (Patents)",
the same grant that accompanies the Go standard library. It gives a
royalty-free patent license for the Go project's implementation, which
terminates for anyone who brings patent litigation alleging that the
implementation infringes a patent.

## Research tools

None of these are linked into the server or included in its image.

| Component | Role | License |
| --- | --- | --- |
| [Ghidra](https://github.com/NationalSecurityAgency/ghidra) and [ghidra-emotionengine-reloaded](https://github.com/chaoticgd/ghidra-emotionengine-reloaded) | Local disassembly and PS2 Emotion Engine support | Apache License 2.0 (upstream root LICENSE); see each distribution for bundled components |
| [Unicorn](https://github.com/unicorn-engine/unicorn) | Native-routine validation in research scripts | See upstream [COPYING](https://github.com/unicorn-engine/unicorn/blob/master/COPYING); the core and bindings have distinct notices |
| [Capstone](https://github.com/capstone-engine/capstone) | Instruction inspection while debugging native harnesses | See the installed version's notices |

Docker, Compose, Python, disc-extraction utilities and emulators are
operator-provided and keep their own licenses. A report of code matching an
upstream project should name the Quetzal path, the upstream path and revision,
so its notice and license treatment can be corrected.
