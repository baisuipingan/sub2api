import type { NativePlugin } from './definitions'

// Immutable definitions for recovering extension snapshots saved by older builds.
// The workflows were adapted from Superpowers 7.0.2 at 22f0b463e7a5.
// The upstream copyright and license are in superpowers.LICENSE.

function workflow(name: string, title: string, description: string, instructions: string): NativePlugin {
  return {
    id: 'builtin-' + name, version: 1, name: title, description, capabilities: [],
    skills: [{
      name, description, instructions, files: {},
      source: { packageName: 'Superpowers', packageVersion: '7.0.2', path: `skills/${name}/SKILL.md` },
    }],
  }
}

const legacyDefaultSkills: readonly NativePlugin[] = [
  workflow('systematic-debugging', '系统化排错', '定位可复现的故障、测试失败、构建问题或行为异常。',
    `Reproduce the problem and capture actual output or file evidence before proposing a fix.
Compare a working case with the failing case. Locate the first boundary at which inputs or outputs diverge.
State one hypothesis and test it with the smallest relevant check. For files, search and read exact ranges and versions.
Patch the source of the failure and verify the original symptom plus nearby behavior.
Use existing browser tools for inspections and assertions. Report what failed when a check cannot run.`),
  workflow('writing-plans', '多步骤任务规划', '把需要修改多个文件或交付多个成果的任务拆成可执行、可核对的步骤。',
    `Inspect the workspace first. Identify the expected outcome, relevant files, and the checks that prove completion.
Use update_plan to record a short ordered plan for substantial work. Keep one active step and update it as evidence changes.
Choose the smallest coherent changes and proceed through them. Ask for input only if a material decision is missing.
Verify affected behavior and deliver the exact verified file versions. Keep straightforward requests direct.`),
  workflow('verification-before-completion', '交付前验证', '在交付文件、修复或项目成果前执行可复核的验证。',
    `Identify the check that proves the requested result and execute it using the available browser tools.
For a web project, validate or build the exact files and run an interaction check where supported.
For an Office artifact, read back the required cells, formulas, sections, or slides.
Review the evidence before claiming completion. Deliver the inspected version and state which checks ran.
Use the relevant checks only. Be clear when a check is static, requires an unavailable tool, or reports a failure.`),
]

const legacyOptionalSkills: readonly NativePlugin[] = [
  workflow('requesting-code-review', '改动审阅', '用独立视角检查关键改动，给出能定位到文件和行的发现。',
    `Identify the intended behavior, exact changed file versions and relevant checks.
If delegate_readonly is available, give a reviewer a narrow assignment with that evidence and the requirements. Use an independent pass yourself when delegation is unavailable.
Review the changed paths for correctness, regressions and missing coverage. State confidence, severity and file or line evidence. Verify each material finding before reporting it.
Keep review read-only unless the user asks for fixes.`),
  workflow('dispatching-parallel-agents', '并行核查', '把互相独立的资料或文件核查交给不同子任务，再汇总依据。',
    `Identify independent evidence questions that can be answered without shared changes or sequential dependencies.
Use delegate_readonly for up to two scoped assignments when it helps. Give each the relevant file names, expected findings and limits.
If the tasks depend on each other, run them in order. If delegation is unavailable, investigate directly.
Read the results, resolve any overlap or contradictions against the actual files and report remaining uncertainty.`),
]

const legacyPruning: NativePlugin = {
  id: 'builtin-context-pruning', version: 1, name: '长对话上下文整理',
  description: '长任务接近上下文预算时精简已完成轮次的重复结果，完整执行记录依然可查。', capabilities: [], skills: [],
}

export const nativeServiceConnectorId = 'builtin-readonly-mcp'
export const legacyDefaultExtensionIds = new Set([legacyPruning.id, ...legacyDefaultSkills.map(skill => skill.id)])
export const legacyWorkflowIds = new Set([...legacyDefaultExtensionIds, ...legacyOptionalSkills.map(skill => skill.id)])
export const legacyNativeExtensions: readonly NativePlugin[] = [...legacyDefaultSkills, ...legacyOptionalSkills, legacyPruning, {
  id: nativeServiceConnectorId, version: 1, name: 'MCP 连接器',
  description: '连接外部服务，使用你明确授权的资源和工具。', capabilities: ['mcp-resources'], skills: [],
}]
