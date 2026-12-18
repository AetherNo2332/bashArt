import { t } from '@/i18n'
import type {
  AgentApprovalSnapshot,
  AgentCapabilities,
  AgentContextUsage,
  AgentEvent,
  AgentMessage,
  AgentPorts,
  AgentReceipt,
  AgentRunRequest,
  AgentSessionSnapshot,
  AgentSessionSummary,
  AgentTraceRow,
  AgentTraceStats,
  AgentTransport,
  ApprovalDecision,
  ModelOption,
  SkillSummary,
} from '@/features/agent'

/**
 * DEV-only 本地演示数据：实现前端已有的 `AgentTransport` 端口，让 agent 面板各区块
 * （消息部件 / 侧栏 / 设置 / 技能库 / 轨迹 / 审批 / 预算环）在不接后端的本地环境可演示。
 *
 * 边界：这是 UI 样式验收用的本地 fixture，**不是后端合同实现**，也不作为任何接口已就绪的证据；
 * 只在 `import.meta.env.DEV` 且 URL 带 `?agentDemo=1` 时由 app 装配层动态加载（生产构建不含）。
 */

const DEMO_IMAGE_SVG = (label: string): string =>
  `data:image/svg+xml;utf8,${encodeURIComponent(
    `<svg xmlns="http://www.w3.org/2000/svg" width="320" height="320" viewBox="0 0 320 320" role="img" aria-label="${label}">` +
      '<rect width="320" height="320" fill="currentColor" opacity="0.10"/>' +
      '<circle cx="238" cy="96" r="44" fill="currentColor" opacity="0.38"/>' +
      '<rect x="24" y="196" width="72" height="100" fill="currentColor" opacity="0.32"/>' +
      '<rect x="112" y="140" width="86" height="156" fill="currentColor" opacity="0.24"/>' +
      '<rect x="0" y="252" width="320" height="68" fill="currentColor" opacity="0.16"/>' +
      '</svg>',
  )}`

function buildMessages(now: number): AgentMessage[] {
  const minute = 60_000
  return [
    {
      id: 'demo-user-1',
      kind: 'user',
      author: t('agent.demo.userAuthor'),
      text: t('agent.demo.user1'),
      reasoning: [],
      toolCalls: [],
      attachments: [
        {
          id: 'demo-att-1',
          kind: 'image',
          label: t('agent.demo.attachmentLabel'),
          previewUrl: DEMO_IMAGE_SVG('reference'),
          status: 'done',
        },
      ],
      createdAt: now - 9 * minute,
    },
    {
      id: 'demo-assistant-1',
      kind: 'assistant',
      author: t('agent.demo.assistantAuthor'),
      text: t('agent.demo.assistant1'),
      reasoning: [
        { id: 'demo-reason-1', text: t('agent.demo.reasoning1') },
        { id: 'demo-reason-2', text: t('agent.demo.reasoning2') },
      ],
      toolCalls: [
        {
          id: 'demo-tool-1',
          toolName: 'canvas.read_node',
          status: 'done',
          summary: t('agent.demo.tool1'),
          category: 'read',
          actions: [{ nodeId: 'node-shot-1', title: t('agent.demo.shot1') }],
        },
        {
          id: 'demo-tool-2',
          toolName: 'vision.inspect',
          status: 'done',
          summary: t('agent.demo.tool2'),
          category: 'vision',
          actions: [
            { nodeId: 'node-shot-1', title: t('agent.demo.shot1Ref') },
            { nodeId: 'node-shot-2', title: t('agent.demo.shot2Ref') },
            { nodeId: 'node-film-1', title: t('agent.demo.storyboard') },
          ],
          listed: true,
        },
        {
          id: 'demo-tool-3',
          toolName: 'canvas.update_node',
          status: 'done',
          summary: t('agent.demo.tool3'),
          category: 'operate',
          retries: [{ attempt: 1, total: 3, label: t('agent.demo.toolRetry') }],
          actions: [{ nodeId: 'node-shot-1', title: t('agent.demo.shot1') }],
        },
      ],
      attachments: [],
      plan: {
        steps: [
          { id: 'demo-step-1', label: t('agent.demo.plan1'), state: 'done' },
          { id: 'demo-step-2', label: t('agent.demo.plan2'), state: 'done' },
          { id: 'demo-step-3', label: t('agent.demo.plan3'), state: 'doing' },
          { id: 'demo-step-4', label: t('agent.demo.plan4'), state: 'pending' },
        ],
      },
      meta: 'agent-demo-fast · 2.4s',
      createdAt: now - 8 * minute,
    },
    {
      id: 'demo-tool-message-1',
      kind: 'tool',
      author: t('agent.demo.assistantAuthor'),
      text: '',
      reasoning: [],
      toolCalls: [
        {
          id: 'demo-tool-4',
          toolName: 'canvas.read_node',
          status: 'done',
          summary: t('agent.demo.tool4'),
          category: 'read',
          actions: [{ nodeId: 'node-shot-2', title: t('agent.demo.shot2') }],
        },
        {
          id: 'demo-tool-5',
          toolName: 'canvas.update_node',
          status: 'failed',
          summary: t('agent.demo.tool3'),
          category: 'operate',
          error: t('agent.demo.toolError'),
        },
      ],
      attachments: [],
      createdAt: now - 6 * minute,
    },
    {
      id: 'demo-error-1',
      kind: 'error',
      author: t('agent.demo.assistantAuthor'),
      text: '',
      reasoning: [],
      toolCalls: [],
      attachments: [],
      error: {
        message: t('agent.demo.errorMessage'),
        severity: 'error',
        runId: 'run-demo-20261217',
        diagnostic: 'agent.demo.timeout',
        meta: 'agent-demo-fast',
      },
      createdAt: now - 5 * minute,
    },
    {
      id: 'demo-assistant-2',
      kind: 'assistant',
      author: t('agent.demo.assistantAuthor'),
      text: t('agent.demo.assistant2'),
      reasoning: [],
      toolCalls: [],
      attachments: [],
      question: {
        question: t('agent.demo.question'),
        allowFreeform: true,
        options: [
          { label: t('agent.demo.option1'), detail: t('agent.demo.option1Detail') },
          { label: t('agent.demo.option2'), detail: t('agent.demo.option2Detail') },
          { label: t('agent.demo.option3'), detail: t('agent.demo.option3Detail') },
        ],
      },
      memoryUpdate: {
        revisionId: 'mem-demo-1',
        status: 'pending',
        summary: t('agent.demo.memorySummary'),
        changes: [
          {
            kind: 'replace',
            section: 'user',
            before: t('agent.demo.memoryBefore'),
            after: t('agent.demo.memoryAfter'),
          },
        ],
      },
      createdAt: now - 4 * minute,
    },
    {
      id: 'demo-compaction-1',
      kind: 'system',
      author: t('agent.demo.assistantAuthor'),
      text: '',
      reasoning: [],
      toolCalls: [],
      attachments: [],
      compaction: { status: 'done', mode: 'structured', text: t('agent.demo.compaction') },
      createdAt: now - 3 * minute,
    },
    {
      id: 'demo-batch-1',
      kind: 'assistant',
      author: t('agent.demo.assistantAuthor'),
      text: '',
      reasoning: [],
      toolCalls: [],
      attachments: [],
      mediaBatch: {
        total: 3,
        phase: 'generating',
        items: [
          { index: 1, title: t('agent.demo.batchItem1'), status: 'succeeded', nodeId: 'node-media-1' },
          { index: 2, title: t('agent.demo.batchItem2'), status: 'submitted', nodeId: 'node-media-2' },
          { index: 3, title: t('agent.demo.batchItem3'), status: 'failed', error: t('agent.demo.errorMessage') },
        ],
      },
      createdAt: now - 2 * minute,
    },
    {
      id: 'demo-user-2',
      kind: 'user',
      author: t('agent.demo.userAuthor'),
      text: t('agent.demo.user2'),
      reasoning: [],
      toolCalls: [],
      attachments: [],
      interjection: 'delivered',
      createdAt: now - minute,
    },
  ]
}

function buildApproval(): AgentApprovalSnapshot {
  return {
    approvalId: 'demo-approval-1',
    title: t('agent.demo.approvalTitle'),
    decided: false,
    reason: '',
    objects: [
      {
        opId: 'op-demo-1',
        label: t('agent.demo.opReplace'),
        decision: 'pending',
        operation: 'replace_text',
        nodeTypeLabel: t('agent.demo.nodeText'),
        fields: ['prompt', 'style'],
        resultTitle: t('agent.demo.resultDusk'),
        nodeId: 'node-shot-1',
      },
      {
        opId: 'op-demo-2',
        label: t('agent.demo.opGenerate'),
        decision: 'pending',
        operation: 'generate_media',
        nodeTypeLabel: t('agent.demo.nodeImage'),
        details: ['16:9', t('agent.demo.detailCount')],
        resultTitle: t('agent.demo.shot1Ref'),
        nodeId: 'node-shot-1',
      },
    ],
  }
}

function buildContext(): AgentContextUsage {
  return {
    measured: true,
    used: 86_400,
    budget: 128_000,
    remaining: 41_600,
    cacheHitRatio: 0.42,
    source: 'provider',
    breakdown: [
      { label: t('agent.demo.contextSystem'), tokens: 12_800 },
      { label: t('agent.demo.contextTools'), tokens: 9_600 },
      { label: t('agent.demo.contextMessages'), tokens: 64_000 },
    ],
  }
}

const DEMO_CAPABILITIES: AgentCapabilities = {
  available: true,
  permissionModes: ['request_approval', 'auto'],
  skills: ['skill.storyboard', 'skill.mood-prompt'],
  writeTools: ['canvas.update_node', 'media.generate'],
}

const DEMO_MODELS: ModelOption[] = [
  {
    id: 'agent-demo-pro',
    label: 'Agent Demo Pro',
    requirements: { text: true, toolCalling: true, streamOutput: true, vision: true },
  },
  {
    id: 'agent-demo-fast',
    label: 'Agent Demo Fast',
    requirements: { text: true, toolCalling: true, streamOutput: true, vision: false },
  },
  {
    id: 'agent-demo-text',
    label: 'Agent Demo Text',
    requirements: { text: true, toolCalling: false, streamOutput: true, vision: false },
  },
]

const DEMO_SKILLS: SkillSummary[] = [
  {
    id: 'skill.storyboard',
    label: t('agent.demo.skill1Label'),
    description: t('agent.demo.skill1Desc'),
    locked: true,
    source: 'default',
    category: 'story',
    author: 'ArrowFX',
    usageCount: 1280,
    selected: true,
  },
  {
    id: 'skill.mood-prompt',
    label: t('agent.demo.skill3Label'),
    description: t('agent.demo.skill3Desc'),
    locked: false,
    source: 'installed',
    category: 'image',
    author: 'ArrowFX',
    usageCount: 864,
    selected: true,
  },
  {
    id: 'skill.character',
    label: t('agent.demo.skill2Label'),
    description: t('agent.demo.skill2Desc'),
    locked: false,
    source: 'installed',
    category: 'story',
    author: 'Studio',
    usageCount: 512,
  },
  {
    id: 'skill.dialogue',
    label: t('agent.demo.skill4Label'),
    description: t('agent.demo.skill4Desc'),
    locked: false,
    source: 'market',
    category: 'text',
    author: 'Studio',
    usageCount: 332,
  },
  {
    id: 'skill.asset-search',
    label: t('agent.demo.skill5Label'),
    description: t('agent.demo.skill5Desc'),
    locked: false,
    source: 'market',
    category: 'assets',
    author: 'ArrowFX',
    usageCount: 208,
  },
  {
    id: 'skill.run-review',
    label: t('agent.demo.skill6Label'),
    description: t('agent.demo.skill6Desc'),
    locked: false,
    source: 'market',
    category: 'ops',
    author: 'ArrowFX',
    usageCount: 96,
  },
]

function buildSessions(now: number): AgentSessionSummary[] {
  const hour = 3_600_000
  return [
    {
      sessionId: 'demo-session-1',
      title: t('agent.demo.session1Title'),
      preview: t('agent.demo.session1Preview'),
      pinned: true,
      updatedAt: now - 2 * 60_000,
    },
    {
      sessionId: 'demo-session-2',
      title: t('agent.demo.session2Title'),
      preview: t('agent.demo.session2Preview'),
      pinned: false,
      updatedAt: now - 5 * hour,
    },
    {
      sessionId: 'demo-session-3',
      title: t('agent.demo.session3Title'),
      preview: t('agent.demo.session3Preview'),
      pinned: false,
      updatedAt: now - 26 * hour,
    },
    {
      sessionId: 'demo-session-4',
      title: t('agent.demo.session4Title'),
      preview: t('agent.demo.session4Preview'),
      pinned: false,
      updatedAt: now - 52 * hour,
    },
  ]
}

function buildTrace(now: number): { stats: AgentTraceStats; rows: AgentTraceRow[] } {
  const rows: AgentTraceRow[] = [
    {
      id: 'demo-trace-1',
      modelId: 'agent-demo-fast',
      used: 86_400,
      cached: 36_288,
      at: now - 40_000,
      step: 4,
      phase: 'after',
      requestId: 'req-demo-0004',
      cacheHitRatio: 0.42,
      inputTokens: 86_400,
      delta: 8_200,
      runId: 'run-demo-20261217',
      systemTokens: 12_800,
      toolTokens: 9_600,
      messageTokens: 64_000,
      totalBytes: 184_320,
      envelopeBytes: 2_048,
      description: t('agent.demo.trace4'),
    },
    {
      id: 'demo-trace-2',
      modelId: 'agent-demo-fast',
      used: 78_200,
      cached: 34_408,
      at: now - 90_000,
      step: 3,
      phase: 'after',
      requestId: 'req-demo-0003',
      cacheHitRatio: 0.44,
      inputTokens: 78_200,
      delta: 12_400,
      runId: 'run-demo-20261217',
      systemTokens: 12_800,
      toolTokens: 9_600,
      messageTokens: 55_800,
      totalBytes: 171_008,
      envelopeBytes: 2_048,
      description: t('agent.demo.trace3'),
    },
    {
      id: 'demo-trace-3',
      modelId: 'agent-demo-fast',
      used: 65_800,
      cached: 31_584,
      at: now - 140_000,
      step: 2,
      phase: 'after',
      requestId: 'req-demo-0002',
      cacheHitRatio: 0.48,
      inputTokens: 65_800,
      delta: 4_600,
      runId: 'run-demo-20261217',
      systemTokens: 12_800,
      toolTokens: 9_600,
      messageTokens: 43_400,
      totalBytes: 152_576,
      envelopeBytes: 2_048,
      description: t('agent.demo.trace2'),
    },
    {
      id: 'demo-trace-4',
      modelId: 'agent-demo-fast',
      used: 61_200,
      cached: 29_376,
      at: now - 200_000,
      step: 1,
      phase: 'before',
      requestId: 'req-demo-0001',
      cacheHitRatio: 0.48,
      inputTokens: 61_200,
      delta: null,
      runId: 'run-demo-20261217',
      systemTokens: 12_800,
      toolTokens: 9_600,
      messageTokens: 38_800,
      totalBytes: 148_480,
      envelopeBytes: 2_048,
      description: t('agent.demo.trace1'),
    },
  ]
  return {
    stats: {
      requests: rows.length,
      totalUsed: 291_600,
      cacheHitRatio: 0.455,
      recentInputTokens: 86_400,
      recentCacheHitRatio: 0.42,
      recentDelta: 8_200,
    },
    rows,
  }
}

export function createAgentDemoPorts(): AgentPorts {
  const now = Date.now()
  const messages = buildMessages(now)
  const approval = buildApproval()
  const trace = buildTrace(now)
  const transport: AgentTransport = {
    async openSession(): Promise<AgentSessionSnapshot> {
      return {
        sessionId: 'demo-session-1',
        messages,
        approval,
        context: buildContext(),
        capabilities: DEMO_CAPABILITIES,
        trace,
      }
    },
    async sendMessage(_sessionId: string, request: AgentRunRequest): Promise<AgentReceipt> {
      const message: AgentMessage = {
        id: `demo-user-${Date.now()}`,
        kind: 'user',
        author: t('agent.demo.userAuthor'),
        text: request.prompt,
        reasoning: [],
        toolCalls: [],
        attachments: [],
        createdAt: Date.now(),
      }
      return { messageId: message.id, messages: [message], conflicts: [] }
    },
    async *subscribeEvents(): AsyncIterable<AgentEvent> {
      // 本地演示不产生流式事件。
      return
    },
    async decideApproval(
      _sessionId: string,
      _approvalId: string,
      _decision: ApprovalDecision,
      _reason: string,
    ): Promise<void> {
      return
    },
    async listModels(): Promise<ModelOption[]> {
      return DEMO_MODELS
    },
    async listSkills(): Promise<SkillSummary[]> {
      return DEMO_SKILLS
    },
    async listSessions(): Promise<AgentSessionSummary[]> {
      return buildSessions(Date.now())
    },
  }
  return { transport, accountScope: 'demo' }
}