export default {
  batchImageGuide: {
    title: '图片批量生成',
    description: '一次提交多条提示词，任务完成后可统一下载图片结果'
  },
  // Home Page
  home: {
    viewOnGithub: '在 GitHub 上查看',
    viewDocs: '查看文档',
    docs: '文档',
    switchToLight: '切换到浅色模式',
    switchToDark: '切换到深色模式',
    switchToSystem: '切换到跟随系统',
    dashboard: '控制台',
    login: '登录',
    getStarted: '立即开始',
    goToDashboard: '进入控制台',
    // 新增：面向用户的价值主张
    heroSubtitle: '一个密钥，畅用多个 AI 模型',
    heroDescription: '无需管理多个订阅账号，一站式接入 Claude、GPT、Gemini 等主流 AI 服务',
    tags: {
      subscriptionToApi: '订阅转 API',
      stickySession: '会话保持',
      realtimeBilling: '按量计费'
    },
    // 用户痛点区块
    painPoints: {
      title: '你是否也遇到这些问题？',
      items: {
        expensive: {
          title: '订阅费用高',
          desc: '每个 AI 服务都要单独订阅，每月支出越来越多'
        },
        complex: {
          title: '多账号难管理',
          desc: '不同平台的账号、密钥分散各处，管理起来很麻烦'
        },
        unstable: {
          title: '服务不稳定',
          desc: '单一账号容易触发限制，影响正常使用'
        },
        noControl: {
          title: '用量无法控制',
          desc: '不知道钱花在哪了，也无法限制团队成员的使用'
        }
      }
    },
    // 解决方案区块
    solutions: {
      title: '我们帮你解决',
      subtitle: '简单三步，开始省心使用 AI'
    },
    features: {
      unifiedGateway: '一键接入',
      unifiedGatewayDesc: '获取一个 API 密钥，即可调用所有已接入的 AI 模型，无需分别申请。',
      multiAccount: '稳定可靠',
      multiAccountDesc: '智能调度多个上游账号，自动切换和负载均衡，告别频繁报错。',
      balanceQuota: '用多少付多少',
      balanceQuotaDesc: '按实际使用量计费，支持设置配额上限，团队用量一目了然。'
    },
    // 优势对比
    comparison: {
      title: '为什么选择我们？',
      headers: {
        feature: '对比项',
        official: '官方订阅',
        us: '本平台'
      },
      items: {
        pricing: {
          feature: '付费方式',
          official: '固定月费，用不完也付',
          us: '按量付费，用多少付多少'
        },
        models: {
          feature: '模型选择',
          official: '单一服务商',
          us: '多模型随意切换'
        },
        management: {
          feature: '账号管理',
          official: '每个服务单独管理',
          us: '统一密钥，一站管理'
        },
        stability: {
          feature: '服务稳定性',
          official: '单账号易触发限制',
          us: '多账号池，自动切换'
        },
        control: {
          feature: '用量控制',
          official: '无法限制',
          us: '可设配额、查明细'
        }
      }
    },
    providers: {
      title: '已支持的 AI 模型',
      description: '一个 API，多种选择',
      supported: '已支持',
      soon: '即将推出',
      claude: 'Claude',
      gemini: 'Gemini',
      antigravity: 'Antigravity',
      more: '更多'
    },
    // CTA 区块
    cta: {
      title: '准备好开始了吗？',
      description: '注册即可获得免费试用额度，体验一站式 AI 服务',
      button: '免费注册'
    },
    footer: {
      allRightsReserved: '保留所有权利。',
      keyUsage: 'Key 用量查询',
      contact: '联系支持'
    },
    // 新版官网首页文案
    nav: {
      keyUsage: 'Key 查询',
      providers: '支持模型',
      capabilities: '核心能力',
      register: '注册'
    },
    hero: {
      badge: '统一 AI 模型接入网关',
      exploreModels: '浏览模型广场',
      queryKeyUsage: 'Key 用量查询',
      protocolsLabel: '协议兼容',
      protocolsValue: 'OpenAI · Anthropic · Gemini',
      routingLabel: '智能调度',
      routingValue: '多账号池 · 会话粘性',
      billingLabel: '透明计费',
      billingValue: '按量计费 · 毫秒级明细'
    },
    playground: {
      title: '一行配置，无缝接入',
      copy: '复制',
      copied: '已复制',
      tabs: {
        claudeCode: 'Claude Code',
        openai: 'OpenAI SDK',
        anthropic: 'Anthropic',
        curl: 'cURL'
      },
      statusReady: '网关就绪',
      traceRoute: '智能路由池',
      traceSticky: '会话保持已开启'
    },
    ecosystem: {
      eyebrow: '模型生态',
      title: '一套标准接口，直连全球主流模型',
      subtitle: '原生兼容主流客户端与官方 SDK，切换模型只需修改一行模型名称。',
      viewAllModels: '在模型广场查看全部模型',
      protocols: {
        anthropic: 'Claude · Messages API',
        openai: 'GPT · Responses & Chat',
        gemini: 'Gemini · Native & OpenAI',
        grok: 'xAI · OpenAI 兼容',
        deepseek: 'Reasoning & Chat',
        kimi: '长上下文 · Moonshot',
        zhipu: 'GLM 系列模型',
        minimax: '多模态与对话'
      }
    },
    bento: {
      eyebrow: '核心架构',
      title: '为高并发与生产级开发打造',
      subtitle: '从个人开发者到团队协作，提供稳定、可观测、成本可控的统一大模型基础设施。',
      gateway: {
        tag: '多协议统一网关',
        title: '无需重构代码，即刻切换模型生态',
        desc: '一个 API 密钥同时支持 OpenAI、Anthropic 与 Gemini 原生协议，开箱适配 Claude Code、Codex、Cursor 及自定义应用。',
        flowClients: '客户端 / SDK',
        flowGateway: '统一路由网关',
        flowUpstreams: '多厂商上游'
      },
      pool: {
        tag: '高可用账号池',
        title: '多账号智能调度与自动容灾',
        desc: '同会话自动粘性绑定以最大化 Prompt Cache 命中，遇上游限流或异常时毫秒级无感切换。',
        nodeActive: '在线调度中',
        nodeStandby: '热备就绪',
        stickyBadge: 'Prompt 缓存粘性绑定'
      },
      billing: {
        tag: '精细化计量',
        title: 'Token 级成本透明与配额风控',
        desc: '精确区分输入、输出与缓存读写计费，支持独立 Key 限额与自助用量查询，账单清晰可溯。',
        cacheHit: '缓存命中',
        costPerReq: '单次成本',
        quotaSafe: 'Key 限额受控'
      },
      quickstart: {
        tag: '极速上手',
        title: '三步接入，30 秒发起首次调用',
        desc: '无需繁琐配置，登录控制台创建 API Key 后替换 Base URL 即可立即使用。',
        step1Title: '创建密钥',
        step1Desc: '登录控制台一键生成专属 API Key，可按需设置额度和分组。',
        step2Title: '替换接口地址',
        step2Desc: '将客户端或 SDK 的 Base URL 指向当前网关地址。',
        step3Title: '实时观测用量',
        step3Desc: '在控制台或 Key 查询页随时查看调用明细与缓存命中率。'
      }
    },
    bottomCta: {
      title: '准备好升级你的 AI 接入体验了吗？',
      subtitle: '立即进入控制台获取 API Key，或先浏览模型广场查看支持的全部模型与倍率。'
    },
    // OxaPay 旗舰级官网文案体系
    flagship: {
      nav: {
        home: '首页',
        models: '支持模型',
        solutions: '核心方案',
        developers: '开发接入',
        faq: '常见问题'
      },
      hero: {
        line1: '新一代 AI 模型接入网关',
        prefix: '面向',
        words: {
          w1: '开发者',
          w2: '编程 Agent',
          w3: '企业团队',
          w4: 'AI 应用'
        },
        subcopy: '一站直连全球主流大模型，低延迟路由、透明按量计费——为个人开发者与高并发团队打造。',
        ctaPrimary: '立即开始',
        ctaSecondary: '登录账号',
        ctaConsole: '进入控制台',
        ctaPlaza: '浏览模型广场'
      },
      mockup: {
        modeConsole: '控制台',
        modeWorkbench: '工作台',
        navDashboard: '仪表盘',
        navUsage: '使用记录',
        navKeys: 'API 密钥',
        navModels: '模型广场',
        navWorkbench: 'AI 工作台',
        navBilling: '账户充值',
        welcomeTitle: '控制台总览',
        welcomeSub: '多协议统一路由运行中 · 全部上游通道健康',
        todayReq: '今日请求',
        todayTokens: '今日 Tokens',
        cacheRate: '缓存命中率',
        avgLatency: '首字延迟',
        trendTitle: '近 14 日调用趋势',
        trendFilter: '按日统计',
        portfolioTitle: '账户余额',
        portfolioSub: '按量计费 · 实时明细与配额控制',
        currentBalance: '可用余额',
        recharge: '充值',
        createKey: '创建密钥',
        activeModels: '在线模型分布',
        liveStatus: '健康在线'
      },
      marquee: {
        link: '浏览支持的全部模型与计费倍率'
      },
      narrative: {
        title: '为规模化生产打造的高可用 AI 网关',
        lead: '我们致力于把繁杂的多厂商密钥管理、协议差异与上游限流彻底隐藏在统一网关之后。',
        tail: '无论你使用 Claude Code、Codex、Cursor 还是自研企业应用，只需一把密钥即可在毫秒级调度下稳定调用全球顶尖模型。'
      },
      why: {
        title: '为什么开发者与团队选择我们',
        lead: '从个人日常编码到百万级 Token 并发生产，',
        tail: '提供可靠、可控、零妥协的基础设施体验。',
        items: {
          unified: {
            title: '统一多协议接入',
            desc: '同时原生兼容 OpenAI、Anthropic 与 Gemini 接口规范，一次集成即可畅用各家旗舰模型。'
          },
          failover: {
            title: '多账号池无感容灾',
            desc: '智能监测上游健康度，遇到单节点限流或抖动时毫秒级切换至热备节点，业务无感知。'
          },
          cache: {
            title: '会话粘性与缓存加速',
            desc: '同一会话自动保持路由粘性，最大化命中 Prompt Cache，大幅降低长上下文输入成本。'
          },
          billing: {
            title: 'Token 级透明计量',
            desc: '精准拆解输入、输出与缓存读写消耗，每笔调用耗时与费用细节实时可查、清晰可溯。'
          },
          agents: {
            title: '原生适配编程 Agent',
            desc: '针对 Claude Code、Codex、Cursor、Cline 等工具链深度调优，长流式输出零丢包。'
          },
          quota: {
            title: '独立 Key 配额风控',
            desc: '支持按密钥设定消费限额、有效期与专属分组路由，团队协作与分账更加安心。'
          },
          observability: {
            title: '全链路实时可观测',
            desc: '控制台内置模型分布、消费趋势与首字延迟监控面板，异常调用与瓶颈一目了然。'
          },
          workbench: {
            title: '内置 AI 工作台体验',
            desc: '除 API 转发外更内置开箱即用的多模型对话工作台，登录即可直接验证提示词与效果。'
          }
        }
      },
      sticky: {
        ch1Title: '一把密钥，统管全局',
        ch1Desc: '在控制台秒级签发专属 API Key，可按项目、团队成员或客户端独立绑定分组与消费上限，随时启停与轮换，彻底告别多平台密钥散落。',
        ch1CardTitle: '密钥创建成功',
        ch1CardSub: '已启用 OpenAI · Anthropic · Gemini 全协议访问',
        ch1CardBtn: '立即配置客户端',
        ch2Title: '一行替换，零重构接入',
        ch2Desc: '完全遵循官方 API 规范。无需更换 SDK、无需重写业务逻辑，只需将 Base URL 指向当前网关并填入密钥，即可在 Claude Code、OpenAI SDK 与 cURL 中立刻生效。',
        ch3Title: '高并发账号池与会话保持',
        ch3Desc: '同一对话上下文自动粘性路由至同节点以最大化 Prompt Cache 命中率；当单个上游触发限流或超时，网关自动毫秒级无缝切流，保证长任务不中断。',
        ch3Badge: '全协议支持 · 零代码重构',
        keysMock: {
          searchPlaceholder: '搜索 API 密钥...',
          colName: '名称',
          colGroup: '绑定分组',
          colToday: '今日消费',
          row1Name: 'Claude Code 主力',
          row2Name: 'Codex / GPT 研发',
          row3Name: 'DeepSeek 自动化',
          row1Group: 'claude-kiro-有缓',
          row2Group: 'GPT-企业级不降智',
          row3Group: 'DeepSeek-满血'
        }
      },
      showcase: {
        headingDark: '不止于 ',
        headingBlue: 'API 转发',
        subtitle: '围绕真实工程场景打造的一体化能力套件，模型比价、工作台对话与配额控制都在同一套设计下协同工作。',
        card1Title: '透明公开的模型广场定价',
        card1Desc: '按分组直观看清折后实付单价、官方参考价与缓存倍率，支持一键复制标准模型 ID。',
        card1Paid: '实付 $/1M',
        card1Official: '官方参考',
        card1Link: '浏览模型广场全部模型',
        card2Title: '开箱即用的内置 AI 工作台',
        card2Desc: '登录即可在控制台与工作台之间一键切换，支持多模型对话、联网搜索与推理强度调节。',
        card2UserMsg: '帮我分析网关日志里首字延迟升高的原因',
        card2AssistantHint: '用时 3 秒 · 已定位上游并发节点',
        card2InputPlaceholder: '发送消息或切换模型继续追问...',
        card2WebSearch: '联网搜索',
        card2Effort: '高',
        card3Title: '分平台配额与风控隔离',
        card3Desc: '按 Anthropic、OpenAI 等平台单独统计今日与累计消费，并支持日/周/月多层额度上限。',
        card3DailyLimit: '日限额',
        card3MonthlyLimit: '月限额',
        bottomCardTitle: '企业级高可用调度',
        bottomCardDesc: '多节点健康探测、流式零缓冲转发与全链路日志审计，支撑团队 7×24 小时稳定开发。',
        statement1: '稳定之上，',
        statement2: '极致体验'
      },
      faq: {
        title: '常见问题',
        q1: '支持哪些客户端和开发框架？',
        a1: '网关原生兼容 OpenAI（Chat Completions & Responses）、Anthropic Messages 以及 Gemini 协议。可直接用于 Claude Code、Codex、Cursor、Cline、Dify、LangChain 及各类官方 SDK。',
        q2: '如何从官方 API 切换到这里？',
        a2: '无需改动业务逻辑。登录控制台创建 API Key 后，只需把客户端或环境变量中的 Base URL 替换为当前站点的接入地址，并将密钥填入即可立即生效。',
        q3: 'Prompt Cache 命中和计费是怎么计算的？',
        a3: '我们会为相同对话自动保持上游节点粘性以提高缓存命中率，并在使用记录中严格区分普通输入、输出与缓存读写 Token，按实际倍率透明扣费。',
        q4: '如何保证多并发下的稳定性和防限流？',
        a4: '后端采用多账号池智能负载均衡与健康探测机制，当某一上游触发速率限制或短暂超时，系统会自动平滑路由至其余健康节点。'
      },
      footer: {
        blurb: '面向开发者与团队的高性能 AI 模型统一接入网关，稳定、透明、开箱即用。',
        colProduct: '产品能力',
        colResources: '快速入口',
        colAccount: '账户'
      }
    }
  },

  // Key Usage Query Page
  keyUsage: {
    title: 'API Key 用量查询',
    subtitle: '输入您的 API Key 以查看实时消费金额与使用状态',
    placeholder: 'sk-ant-mirror-xxxxxxxxxxxx',
    query: '查询',
    querying: '查询中...',
    privacyNote: '您的 Key 仅在浏览器本地处理，不会被存储',
    dateRange: '统计范围:',
    dateRangeToday: '今日',
    dateRange7d: '7 天',
    dateRange30d: '30 天',
    dateRange90d: '90 天',
    dateRangeCustom: '自定义',
    apply: '应用',
    used: '已使用',
    detailInfo: '详细信息',
    tokenStats: 'Token 统计',
    dailyDetail: '按日明细',
    modelStats: '模型用量统计',
    // Table headers
    date: '日期',
    model: '模型',
    requests: '请求数',
    inputTokens: '输入 Tokens',
    outputTokens: '输出 Tokens',
    cacheCreationTokens: '缓存创建',
    cacheReadTokens: '缓存读取',
    cacheWriteTokens: '缓存写入',
    totalTokens: '总 Tokens',
    cost: '费用',
    // Status
    quotaMode: 'Key 限额模式',
    walletBalance: '钱包余额',
    // Ring card titles
    totalQuota: '总额度',
    limit5h: '5 小时限额',
    limitDaily: '日限额',
    limit7d: '7 天限额',
    limitWeekly: '周限额',
    limitMonthly: '月限额',
    // Detail rows
    remainingQuota: '剩余额度',
    expiresAt: '过期时间',
    todayExpires: '(今日到期)',
    daysLeft: '({days} 天)',
    usedQuota: '已用额度',
    resetNow: '即将重置',
    subscriptionType: '订阅类型',
    billingType: '计费方式',
    subscriptionExpires: '订阅到期',
    // Usage stat cells
    todayRequests: '今日请求',
    todayInputTokens: '今日输入',
    todayOutputTokens: '今日输出',
    todayTokens: '今日 Tokens',
    todayCacheCreation: '今日缓存创建',
    todayCacheRead: '今日缓存读取',
    todayCost: '今日费用',
    rpmTpm: 'RPM / TPM',
    totalRequests: '累计请求',
    totalInputTokens: '累计输入',
    totalOutputTokens: '累计输出',
    totalTokensLabel: '累计 Tokens',
    totalCacheCreation: '累计缓存创建',
    totalCacheRead: '累计缓存读取',
    totalCost: '累计费用',
    avgDuration: '平均耗时',
    // Messages
    enterApiKey: '请输入 API Key',
    querySuccess: '查询成功',
    queryFailed: '查询失败',
    queryFailedRetry: '查询失败，请稍后重试',
    noDailyUsage: '暂无按日用量数据',
  },

  // Setup Wizard
  setup: {
    title: 'Sub2API 安装向导',
    description: '配置您的 Sub2API 实例',
    database: {
      title: '数据库配置',
      description: '连接到您的 PostgreSQL 数据库',
      host: '主机',
      port: '端口',
      username: '用户名',
      password: '密码',
      databaseName: '数据库名称',
      sslMode: 'SSL 模式',
      passwordPlaceholder: '密码',
      ssl: {
        disable: '禁用',
        require: '要求',
        verifyCa: '验证 CA',
        verifyFull: '完全验证'
      }
    },
    redis: {
      title: 'Redis 配置',
      description: '连接到您的 Redis 服务器',
      host: '主机',
      port: '端口',
      username: '用户名（可选）',
      password: '密码（可选）',
      database: '数据库',
      usernamePlaceholder: '默认用户留空',
      passwordPlaceholder: '密码',
      enableTls: '启用 TLS',
      enableTlsHint: '连接 Redis 时使用 TLS（公共 CA 证书）'
    },
    admin: {
      title: '管理员账户',
      description: '创建您的管理员账户',
      email: '邮箱',
      password: '密码',
      confirmPassword: '确认密码',
      passwordPlaceholder: '至少 8 个字符',
      confirmPasswordPlaceholder: '确认密码',
      passwordMismatch: '密码不匹配'
    },
    ready: {
      title: '准备安装',
      description: '检查您的配置并完成安装',
      database: '数据库',
      redis: 'Redis',
      adminEmail: '管理员邮箱'
    },
    status: {
      testing: '测试中...',
      success: '连接成功',
      testConnection: '测试连接',
      installing: '安装中...',
      completeInstallation: '完成安装',
      completed: '安装完成！',
      redirecting: '正在跳转到登录页面...',
      restarting: '服务正在重启，请稍候...',
      timeout: '服务重启时间超出预期，请手动刷新页面。'
    }
  },

  // Common
}
