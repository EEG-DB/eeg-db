---
name: eegdb-development
description: "Implement, refactor, test, or document code in the EEGDB repository. Use for EEGDB feature work, structural cleanup, API or protocol changes, configuration changes, bug fixes, and multi-item implementation plans that require one focused Git commit per completed item. Treat EEGDB as a new project: replace obsolete code, formats, and protocols directly unless the user explicitly requests compatibility."
---

# EEGDB 开发

采用清晰的直接替换方式修改代码。每个完成的工作项应独立验证并提交。

## 工作项流程

1. 修改前检查工作区，保留与当前任务无关的用户改动，提交时排除这些改动。
2. 对包含多个工作项的请求，先给出具体执行顺序。每项应是可独立验证的完整结果，避免按文件或机械步骤人为拆分提交。
3. 完成当前工作项所需的代码、测试、生成文件、配置和文档。
4. 按改动范围验证。至少格式化修改过的 Go 文件，运行相关测试和 `git diff --check`。涉及相应内容时，补充完整测试、`go vet`、协议 fixture 生成、Swagger 生成或构建。
5. 检查暂存范围，用简洁的祈使句提交说明完成当前工作项。
6. 提交成功后继续下一项。
7. 最后一项结束后，在可行时运行仓库级检查，并报告所有提交。用户明确要求推送时才推送。

工作项应完成后再提交。若实现受阻，先修复问题或明确报告阻塞原因。

## 直接替换旧实现

将项目视为尚无既有安装用户的新项目。

- 可直接调整当前 API、数据格式、文件布局、配置及协议。
- 在同一工作项中更新仓库内所有调用方、客户端、测试、fixture、生成代码和文档。
- 完成迁移后移除被替代的实现。
- 用户未明确要求时，避免为旧项目数据添加兼容别名、弃用包装、双读双写、版本协商、回退解析、兼容开关或迁移逻辑。
- 使用单一规范表示，并清楚拒绝非法输入。

对于外部标准或第三方要求的互操作性，应保留必要支持。上述原则针对项目已淘汰的接口与格式。

## 代码清晰度

- 用满足要求的最小设计实现功能。
- 使用职责明确的包、范围适当的接口、显式依赖和直接的控制流。
- 避免推测性的抽象、重复适配器、隐藏的全局状态，以及未形成实际边界或策略的透传层。
- 遵循现有 Go 命名与错误处理习惯。
- 测试覆盖可观察行为、边界条件和失败路径。

## 注释要求

- 导出的 Go 标识符无法仅凭名称表达完整契约时，应补充说明。
- 解释设计原因、不变量、所有权、并发规则、协议帧、单位及不明显的边界情况。
- 注释随行为变化同步更新。
- 避免逐行复述代码或描述显而易见的语句。

---

# EEGDB Development

Apply changes as clean replacements and keep each completed item in its own
verified commit.

## Work Item Workflow

1. Inspect the worktree before editing. Preserve unrelated user changes and
   never include them in a commit.
2. For a request containing multiple items, publish a concrete ordered plan.
   Define an item as one coherent, independently verifiable outcome; do not
   create artificial commits for individual files or mechanical substeps.
3. Complete only the current item, including its code, tests, generated files,
   configuration, and documentation.
4. Run validation proportional to the change. At minimum, format changed Go
   files, run focused tests, and run `git diff --check`. Use broader tests,
   `go vet`, protocol fixture generation, Swagger generation, or builds when
   the affected surface requires them.
5. Review the staged scope and commit the completed item with a concise
   imperative message.
6. Continue to the next item only after the commit succeeds.
7. After the final item, run repository-wide validation when practical and
   report every created commit. Push only when the user explicitly requests it.

Do not commit an incomplete item merely to satisfy the one-commit-per-item
rule. Fix its implementation or report the blocker first.

## Replace Without Compatibility

Treat the repository as a new project with no installed base to preserve.

- Change the current API, data format, file layout, configuration, or protocol
  directly.
- Update all in-repository callers, clients, tests, fixtures, generated code,
  and documentation in the same work item.
- Remove superseded implementations after migration.
- Do not add legacy aliases, deprecated wrappers, dual-read or dual-write
  paths, version negotiation, fallback parsing, compatibility flags, or
  migrations for old project data unless the user explicitly asks for them.
- Prefer one canonical representation and fail clearly on invalid input.

When an external standard or third-party compatibility requirement exists,
preserve that requirement; "no old compatibility" applies to obsolete EEGDB
interfaces and formats, not required interoperability.

## Keep Code Clear

- Implement the smallest design that fully satisfies the requirement.
- Prefer focused packages, narrow interfaces, explicit dependencies, and
  straightforward control flow.
- Avoid speculative abstractions, duplicate adapters, hidden global state, and
  pass-through layers that add no boundary or policy.
- Follow existing Go naming and error-handling conventions.
- Write tests around observable behavior, boundary cases, and failure paths.

## Write Useful Comments

- Document exported Go identifiers where the name alone does not fully express
  their contract.
- Explain design reasons, invariants, ownership, concurrency rules, protocol
  framing, units, and non-obvious edge cases.
- Keep comments synchronized with behavior.
- Do not narrate obvious statements or restate the code line by line.
