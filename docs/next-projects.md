# Next projects to rebuild in Go

Three open source projects to recreate in Go, each focused on AI agents, AI, or blockchain (no smart contracts).

| #   | Project                            | What you learn                                  | Effort     |
| --- | ---------------------------------- | ----------------------------------------------- | ---------- |
| 1   | llama2.c in Go                     | How an LLM runs: weights, attention, sampling   | ~1 week    |
| 2   | Jeiwan's Building Blockchain in Go | Bitcoin internals: PoW, UTXO, wallets, P2P      | ~1–2 weeks |
| 3   | Aider's repo-map                   | How coding agents fit a whole repo into context | ~1 week    |

Pick llama2.c to understand the model side. Pick repo-map to make `mini` directly better.

---

## 1. llama2.c in Go

**What it is:** Andrej Karpathy's llama2.c runs a Llama-2 style model in about 700 lines of C (`run.c`). It uses small models trained on TinyStories (15M, 42M and 110M parameters), which run fast on a laptop CPU.

**Links**

- Original: https://github.com/karpathy/llama2.c (port `run.c`)
- Model files: https://huggingface.co/karpathy/tinyllamas (start with `stories15M.bin`)
- Existing Go ports, to check your work against. Don't copy from them:
  - https://github.com/tmc/go-llama2
  - nikolaydubina/llama2.go

**Steps**

1. Read the model file (`.bin`): the header config, then the weight arrays.
2. Tokenizer: load `tokenizer.bin`, then BPE encode and decode.
3. Math pieces: matrix multiply, RMSNorm, softmax.
4. Forward pass: RoPE, multi-head attention, KV cache, SwiGLU feed-forward layer.
5. Sampling: greedy, temperature, top-p.
6. Speed: split the matrix multiply across goroutines, then measure tokens per second.

**Done when:** your output matches the C version token for token at temperature 0.

**Blog angle:** "I built an agent; now I built the model runtime under it."

---

## 2. Jeiwan's Building Blockchain in Go

**What it is:** a 7-part tutorial series that builds a simplified Bitcoin in Go. No smart contracts.

**Links**

- Series: https://jeiwan.net/posts/building-blockchain-in-go-part-1/
- Code: https://github.com/Jeiwan/blockchain_go (each part has its own branch)
- Overview: https://deepwiki.com/Jeiwan/blockchain_go

**Parts**

1. Basic prototype: blocks and hashing.
2. Proof of work.
3. Saving to disk and a CLI.
4. Transactions and the UTXO model.
5. Addresses and ECDSA wallets.
6. Transactions part 2: Merkle trees and mining rewards.
7. Networking between nodes.

**Note:** the series is from 2017 and uses BoltDB. Use bbolt instead, the maintained fork: https://github.com/etcd-io/bbolt

**Going further, Tendermint-style BFT consensus**

- Paper, "The latest gossip on BFT consensus": https://arxiv.org/abs/1807.04938
- CometBFT, the Go implementation: https://github.com/cometbft/cometbft
- Build a few validators that run propose, pre-vote and pre-commit rounds and keep working when one of them lies.

---

## 3. Aider's repo-map

**What it is:** Aider sends the model a short outline of the whole repo: important files, classes, functions and their signatures, sized to fit a token budget. It parses code with tree-sitter and ranks files with PageRank by how often their symbols are used elsewhere.

**Links**

- Blog post: https://aider.chat/2023/10/22/repomap.html
- Docs: https://aider.chat/docs/repomap.html
- Source: https://github.com/Aider-AI/aider/blob/main/aider/repomap.py
- Walkthroughs:
  - https://deepwiki.com/Aider-AI/aider/4.1-repository-mapping
  - https://dev.to/masihmoafi/how-aider-works-under-the-hood-3ik7
- Go bindings for tree-sitter: https://github.com/tree-sitter/go-tree-sitter (needs cgo)

**Steps**

1. Walk the repo and parse each file with tree-sitter.
2. Pull out definitions and references with the language's `tags.scm` queries.
3. Build a graph: file A links to file B when A uses a symbol B defines.
4. Rank files with PageRank, and boost the ones the user mentioned.
5. Print the top symbols until the token budget runs out.
6. Add the result to `mini`'s system prompt, then compare how quickly it finds the right files with and without the map.

**Tip:** start with Go files only, then add more languages.

Eval harness. About 10 small tasks, each with a script that checks the result: "fix this failing test", "add a flag", "find the bug". Run mini on all of them and get a pass rate. By then you'll have changed a lot (MCP, compaction) with no way to tell whether mini got better or worse. Every later step needs this. It also makes a good blog post: "how I measure my agent". 2. File tools: read_file and edit, plus auto-approve for read-only tools. Small models make mistakes editing files through sed in bash. A find-and-replace edit tool should make them succeed more often, and your evals will show by how much. Your IsReadOnly() method finally gets used: reads run without asking, writes still ask. 3. Aider's repo-map. It helps the agent find the right files in big repos. Use the evals again to see whether the map helps. 4. Subagents. A tool that runs a fresh agent w
