export default {
  batchImageGuide: {
    title: 'Batch Image Generation',
    description: 'Submit multiple prompts in one job and download the generated images when complete'
  },
  // Home Page
  home: {
    viewOnGithub: 'View on GitHub',
    viewDocs: 'View Documentation',
    docs: 'Docs',
    switchToLight: 'Switch to Light Mode',
    switchToDark: 'Switch to Dark Mode',
    switchToSystem: 'Switch to System',
    dashboard: 'Dashboard',
    login: 'Login',
    getStarted: 'Get Started',
    goToDashboard: 'Go to Dashboard',
    // User-focused value proposition
    heroSubtitle: 'One Key, All AI Models',
    heroDescription: 'No need to manage multiple subscriptions. Access Claude, GPT, Gemini and more with a single API key',
    tags: {
      subscriptionToApi: 'Subscription to API',
      stickySession: 'Session Persistence',
      realtimeBilling: 'Pay As You Go'
    },
    // Pain points section
    painPoints: {
      title: 'Sound Familiar?',
      items: {
        expensive: {
          title: 'High Subscription Costs',
          desc: 'Paying for multiple AI subscriptions that add up every month'
        },
        complex: {
          title: 'Account Chaos',
          desc: 'Managing scattered accounts and API keys across different platforms'
        },
        unstable: {
          title: 'Service Interruptions',
          desc: 'Single accounts hitting rate limits and disrupting your workflow'
        },
        noControl: {
          title: 'No Usage Control',
          desc: "Can't track where your money goes or limit team member usage"
        }
      }
    },
    // Solutions section
    solutions: {
      title: 'We Solve These Problems',
      subtitle: 'Three simple steps to stress-free AI access'
    },
    features: {
      unifiedGateway: 'One-Click Access',
      unifiedGatewayDesc: 'Get a single API key to call all connected AI models. No separate applications needed.',
      multiAccount: 'Always Reliable',
      multiAccountDesc: 'Smart routing across multiple upstream accounts with automatic failover. Say goodbye to errors.',
      balanceQuota: 'Pay What You Use',
      balanceQuotaDesc: 'Usage-based billing with quota limits. Full visibility into team consumption.'
    },
    // Comparison section
    comparison: {
      title: 'Why Choose Us?',
      headers: {
        feature: 'Comparison',
        official: 'Official Subscriptions',
        us: 'Our Platform'
      },
      items: {
        pricing: {
          feature: 'Pricing',
          official: 'Fixed monthly fee, pay even if unused',
          us: 'Pay only for what you use'
        },
        models: {
          feature: 'Model Selection',
          official: 'Single provider only',
          us: 'Switch between models freely'
        },
        management: {
          feature: 'Account Management',
          official: 'Manage each service separately',
          us: 'Unified key, one dashboard'
        },
        stability: {
          feature: 'Stability',
          official: 'Single account rate limits',
          us: 'Multi-account pool, auto-failover'
        },
        control: {
          feature: 'Usage Control',
          official: 'Not available',
          us: 'Quotas & detailed analytics'
        }
      }
    },
    providers: {
      title: 'Supported AI Models',
      description: 'One API, Multiple Choices',
      supported: 'Supported',
      soon: 'Soon',
      claude: 'Claude',
      gemini: 'Gemini',
      antigravity: 'Antigravity',
      more: 'More'
    },
    // CTA section
    cta: {
      title: 'Ready to Get Started?',
      description: 'Sign up now and get free trial credits to experience seamless AI access',
      button: 'Sign Up Free'
    },
    footer: {
      allRightsReserved: 'All rights reserved.',
      keyUsage: 'Key Usage',
      contact: 'Support'
    },
    // New landing homepage copy
    nav: {
      keyUsage: 'Key Usage',
      providers: 'Models',
      capabilities: 'Architecture',
      register: 'Sign Up'
    },
    hero: {
      badge: 'Unified AI API Gateway',
      exploreModels: 'Explore Models',
      queryKeyUsage: 'Check Key Usage',
      protocolsLabel: 'Protocols',
      protocolsValue: 'OpenAI · Anthropic · Gemini',
      routingLabel: 'Resilience',
      routingValue: 'Multi-Pool · Sticky Session',
      billingLabel: 'Billing',
      billingValue: 'Pay-as-you-go · Live Metrics'
    },
    playground: {
      title: 'Drop-in Integration',
      copy: 'Copy',
      copied: 'Copied',
      tabs: {
        claudeCode: 'Claude Code',
        openai: 'OpenAI SDK',
        anthropic: 'Anthropic',
        curl: 'cURL'
      },
      statusReady: 'Gateway Ready',
      traceRoute: 'Auto-Routed Pool',
      traceSticky: 'Sticky Session'
    },
    ecosystem: {
      eyebrow: 'Model Ecosystem',
      title: 'One Standard Endpoint, Every Leading Model',
      subtitle: 'Natively compatible with official SDKs and coding agents. Switch models with a single parameter.',
      viewAllModels: 'Browse all models in Model Plaza',
      protocols: {
        anthropic: 'Claude · Messages API',
        openai: 'GPT · Responses & Chat',
        gemini: 'Gemini · Native & OpenAI',
        grok: 'xAI · OpenAI Compatible',
        deepseek: 'Reasoning & Chat',
        kimi: 'Long Context · Moonshot',
        zhipu: 'GLM Series',
        minimax: 'Multimodal & Chat'
      }
    },
    bento: {
      eyebrow: 'Core Architecture',
      title: 'Engineered for Production Workloads',
      subtitle: 'Reliable, observable, and cost-controlled AI gateway infrastructure for solo builders and teams.',
      gateway: {
        tag: 'Unified Protocol Gateway',
        title: 'Zero Code Rewrite Across Ecosystems',
        desc: 'One API key serves native OpenAI, Anthropic, and Gemini protocols — ready for Claude Code, Codex, Cursor, and custom apps.',
        flowClients: 'Clients & Agents',
        flowGateway: 'Unified Gateway',
        flowUpstreams: 'Multi-Provider'
      },
      pool: {
        tag: 'High-Availability Pool',
        title: 'Smart Pooling & Auto-Failover',
        desc: 'Sticky session affinity maximizes prompt cache hit rates while failing over automatically on upstream throttling.',
        nodeActive: 'Active',
        nodeStandby: 'Standby',
        stickyBadge: 'Prompt Cache Affinity'
      },
      billing: {
        tag: 'Precision Billing',
        title: 'Per-Token Telemetry & Quotas',
        desc: 'Separate accounting for input, output, and prompt cache tokens with per-key quotas and self-service usage lookup.',
        cacheHit: 'Cache Hit',
        costPerReq: 'Avg Cost',
        quotaSafe: 'Quota Enforced'
      },
      quickstart: {
        tag: 'Quick Start',
        title: 'Three Steps to Your First Request',
        desc: 'Create an API key in the console, swap your Base URL, and start shipping in seconds.',
        step1Title: 'Create Key',
        step1Desc: 'Generate an API key in the console with optional quota limits.',
        step2Title: 'Point Base URL',
        step2Desc: 'Set your SDK or coding agent Base URL to this gateway.',
        step3Title: 'Observe & Scale',
        step3Desc: 'Inspect token usage, latency, and cache hit rates in real time.'
      }
    },
    bottomCta: {
      title: 'Ready to Unify Your AI Infrastructure?',
      subtitle: 'Open the console to create your API key, or inspect all supported models and pricing in the Model Plaza.'
    },
    // OxaPay-inspired flagship homepage copy
    flagship: {
      nav: {
        home: 'Home',
        models: 'Supported Models',
        solutions: 'Solutions',
        developers: 'Developers',
        faq: 'FAQs'
      },
      hero: {
        line1: 'Unified AI model gateway',
        prefix: 'built for',
        words: {
          w1: 'Developers',
          w2: 'Coding Agents',
          w3: 'Enterprises',
          w4: 'AI Products'
        },
        subcopy: 'Access every leading AI model through one standard endpoint with ultra-low latency and transparent pay-as-you-go billing.',
        ctaPrimary: 'Get Started',
        ctaSecondary: 'Sign In',
        ctaConsole: 'Open Console',
        ctaPlaza: 'Explore Models'
      },
      mockup: {
        modeConsole: 'Console',
        modeWorkbench: 'Workbench',
        navDashboard: 'Dashboard',
        navUsage: 'Usage Logs',
        navKeys: 'API Keys',
        navModels: 'Model Plaza',
        navWorkbench: 'AI Workbench',
        navBilling: 'Top Up',
        welcomeTitle: 'Gateway Overview',
        welcomeSub: 'All upstream clusters operational · Low-latency routing active',
        todayReq: 'Today Requests',
        todayTokens: 'Today Tokens',
        cacheRate: 'Cache Hit Rate',
        avgLatency: 'Avg TTFT',
        trendTitle: '14-Day Request Volume',
        trendFilter: 'Daily',
        portfolioTitle: 'Account Balance',
        portfolioSub: 'Pay-as-you-go · Live quotas & telemetry',
        currentBalance: 'Available Balance',
        recharge: 'Top Up',
        createKey: 'New Key',
        activeModels: 'Active Models',
        liveStatus: 'Operational'
      },
      marquee: {
        link: 'Check all supported models and pricing'
      },
      narrative: {
        title: 'A Scalable AI Model Gateway Built for Production',
        lead: 'We abstract away fragmented API keys, protocol mismatches, and upstream throttling behind one resilient gateway.',
        tail: 'Whether powering Claude Code, Codex, Cursor, or enterprise products, a single key unlocks frontier models with millisecond failover.'
      },
      why: {
        title: 'Why Teams Build on Our Gateway',
        lead: 'From daily coding workflows to millions of production tokens, ',
        tail: 'engineered for reliability, visibility, and total cost control.',
        items: {
          unified: {
            title: 'Native Multi-Protocol',
            desc: 'Full compatibility with OpenAI, Anthropic, and Gemini native endpoints from a single unified key.'
          },
          failover: {
            title: 'Instant Pool Failover',
            desc: 'Continuous health probing routes seamlessly around upstream rate limits and transient errors.'
          },
          cache: {
            title: 'Prompt Cache Affinity',
            desc: 'Sticky session routing pins multi-turn conversations to maximize prompt cache hit ratios and lower cost.'
          },
          billing: {
            title: 'Per-Token Transparency',
            desc: 'Granular telemetry breaks down input, output, and cached tokens with exact per-request cost tracking.'
          },
          agents: {
            title: 'Coding Agent Ready',
            desc: 'Zero-buffer SSE streaming tuned specifically for Claude Code, Codex, Cursor, and Cline workflows.'
          },
          quota: {
            title: 'Granular Key Quotas',
            desc: 'Assign independent spending caps, expirations, and model groups to every API key you issue.'
          },
          observability: {
            title: 'Real-Time Telemetry',
            desc: 'Inspect model distribution, latency trends, and consumption breakdowns right from the console.'
          },
          workbench: {
            title: 'Built-in AI Workbench',
            desc: 'Switch seamlessly from API infrastructure to an integrated multi-model chat workbench inside the same account.'
          }
        }
      },
      sticky: {
        ch1Title: 'One Key, Full Control',
        ch1Desc: 'Issue scoped API keys in seconds with independent group routing and spending caps per project or teammate, keeping credentials unified and manageable.',
        ch1CardTitle: 'API Key Ready',
        ch1CardSub: 'Authorized for OpenAI, Anthropic & Gemini protocols',
        ch1CardBtn: 'Start Integrating',
        ch2Title: 'Drop-In Developer Experience',
        ch2Desc: '100% compatible with official SDKs. Keep your existing codebase — just swap Base URL and API key to route across Claude Code, OpenAI SDK, and cURL.',
        ch3Title: 'Sticky Sessions & Resilient Pooling',
        ch3Desc: 'Keep multi-turn sessions pinned for maximum prompt cache hits while automatically failing over around upstream throttling without breaking active streams.',
        ch3Badge: 'All Protocols · Zero Rewrite',
        keysMock: {
          searchPlaceholder: 'Search API keys...',
          colName: 'Name',
          colGroup: 'Group',
          colToday: 'Today',
          row1Name: 'Claude Code Prod',
          row2Name: 'Codex / GPT Dev',
          row3Name: 'DeepSeek Automation',
          row1Group: 'claude-kiro-cache',
          row2Group: 'GPT-Enterprise',
          row3Group: 'DeepSeek-Full'
        }
      },
      showcase: {
        headingDark: 'One ',
        headingBlue: 'More Thing',
        subtitle: 'Beyond raw API proxying — model pricing discovery, an integrated AI workbench, and granular platform quotas all under one unified design.',
        card1Title: 'Transparent Model Plaza Pricing',
        card1Desc: 'Inspect discounted effective pricing alongside official rates and prompt cache multipliers at a glance.',
        card1Paid: 'Paid $/1M',
        card1Official: 'Official',
        card1Link: 'Browse all models in Model Plaza',
        card2Title: 'Built-in AI Workbench',
        card2Desc: 'Switch seamlessly between Console and Workbench with multi-model chat, web search, and reasoning depth controls.',
        card2UserMsg: 'Identify the root cause of elevated TTFT in these gateway logs',
        card2AssistantHint: '3s · Upstream cluster isolated',
        card2InputPlaceholder: 'Send a follow-up or switch model...',
        card2WebSearch: 'Web Search',
        card2Effort: 'High',
        card3Title: 'Per-Platform Quotas & Guardrails',
        card3Desc: 'Track spending separately for Anthropic and OpenAI with configurable daily, weekly, and monthly limits.',
        card3DailyLimit: 'Daily',
        card3MonthlyLimit: 'Monthly',
        bottomCardTitle: 'Enterprise-Grade Routing',
        bottomCardDesc: 'Continuous health checks, zero-buffer SSE streaming, and full audit logs built for 24/7 engineering teams.',
        statement1: 'Engineered for ',
        statement2: 'Speed & Scale'
      },
      faq: {
        title: 'FAQs',
        q1: 'Which protocols and coding tools are supported?',
        a1: 'The gateway natively supports OpenAI (Chat Completions & Responses), Anthropic Messages, and Gemini APIs. It works out of the box with Claude Code, Codex, Cursor, Cline, and official SDKs.',
        q2: 'How do I migrate from official provider APIs?',
        a2: 'No code rewrite is required. Create an API key in your console, point your Base URL to this gateway, and replace your API key to start routing immediately.',
        q3: 'How are prompt cache hits tracked and billed?',
        a3: 'Sticky session routing pins active threads to the same upstream slot to boost prompt cache hits, with separate transparent accounting for input, output, and cached tokens.',
        q4: 'How does the gateway prevent rate-limit disruptions?',
        a4: 'Upstream requests are balanced across multi-account pools with automatic health probing and instant failover whenever an account approaches throttling.'
      },
      footer: {
        blurb: 'High-performance unified AI model gateway engineered for developers and teams.',
        colProduct: 'Platform',
        colResources: 'Resources',
        colAccount: 'Account'
      }
    }
  },

  // Key Usage Query Page
  keyUsage: {
    title: 'API Key Usage',
    subtitle: 'Enter your API Key to view real-time spending and usage status',
    placeholder: 'sk-ant-mirror-xxxxxxxxxxxx',
    query: 'Query',
    querying: 'Querying...',
    privacyNote: 'Your Key is processed locally in the browser and will not be stored',
    dateRange: 'Date Range:',
    dateRangeToday: 'Today',
    dateRange7d: '7 Days',
    dateRange30d: '30 Days',
    dateRange90d: '90 Days',
    dateRangeCustom: 'Custom',
    apply: 'Apply',
    used: 'Used',
    detailInfo: 'Detail Information',
    tokenStats: 'Token Statistics',
    dailyDetail: 'Daily Detail',
    modelStats: 'Model Usage Statistics',
    // Table headers
    date: 'Date',
    model: 'Model',
    requests: 'Requests',
    inputTokens: 'Input Tokens',
    outputTokens: 'Output Tokens',
    cacheCreationTokens: 'Cache Creation',
    cacheReadTokens: 'Cache Read',
    cacheWriteTokens: 'Cache Write',
    totalTokens: 'Total Tokens',
    cost: 'Cost',
    // Status
    quotaMode: 'Key Quota Mode',
    walletBalance: 'Wallet Balance',
    // Ring card titles
    totalQuota: 'Total Quota',
    limit5h: '5-Hour Limit',
    limitDaily: 'Daily Limit',
    limit7d: '7-Day Limit',
    limitWeekly: 'Weekly Limit',
    limitMonthly: 'Monthly Limit',
    // Detail rows
    remainingQuota: 'Remaining Quota',
    expiresAt: 'Expires At',
    todayExpires: '(expires today)',
    daysLeft: '({days} days)',
    usedQuota: 'Used Quota',
    resetNow: 'Resetting soon',
    subscriptionType: 'Subscription Type',
    billingType: 'Billing Type',
    subscriptionExpires: 'Subscription Expires',
    // Usage stat cells
    todayRequests: 'Today Requests',
    todayInputTokens: 'Today Input',
    todayOutputTokens: 'Today Output',
    todayTokens: 'Today Tokens',
    todayCacheCreation: 'Today Cache Creation',
    todayCacheRead: 'Today Cache Read',
    todayCost: 'Today Cost',
    rpmTpm: 'RPM / TPM',
    totalRequests: 'Total Requests',
    totalInputTokens: 'Total Input',
    totalOutputTokens: 'Total Output',
    totalTokensLabel: 'Total Tokens',
    totalCacheCreation: 'Total Cache Creation',
    totalCacheRead: 'Total Cache Read',
    totalCost: 'Total Cost',
    avgDuration: 'Avg Duration',
    // Messages
    enterApiKey: 'Please enter an API Key',
    querySuccess: 'Query successful',
    queryFailed: 'Query failed',
    queryFailedRetry: 'Query failed, please try again later',
    noDailyUsage: 'No daily usage data',
  },

  // Setup Wizard
  setup: {
    title: 'Sub2API Setup',
    description: 'Configure your Sub2API instance',
    database: {
      title: 'Database Configuration',
      description: 'Connect to your PostgreSQL database',
      host: 'Host',
      port: 'Port',
      username: 'Username',
      password: 'Password',
      databaseName: 'Database Name',
      sslMode: 'SSL Mode',
      passwordPlaceholder: 'Password',
      ssl: {
        disable: 'Disable',
        require: 'Require',
        verifyCa: 'Verify CA',
        verifyFull: 'Verify Full'
      }
    },
    redis: {
      title: 'Redis Configuration',
      description: 'Connect to your Redis server',
      host: 'Host',
      port: 'Port',
      username: 'Username (optional)',
      password: 'Password (optional)',
      database: 'Database',
      usernamePlaceholder: 'Leave empty for default user',
      passwordPlaceholder: 'Password',
      enableTls: 'Enable TLS',
      enableTlsHint: 'Use TLS when connecting to Redis (public CA certs)'
    },
    admin: {
      title: 'Admin Account',
      description: 'Create your administrator account',
      email: 'Email',
      password: 'Password',
      confirmPassword: 'Confirm Password',
      passwordPlaceholder: 'Min 8 characters',
      confirmPasswordPlaceholder: 'Confirm password',
      passwordMismatch: 'Passwords do not match'
    },
    ready: {
      title: 'Ready to Install',
      description: 'Review your configuration and complete setup',
      database: 'Database',
      redis: 'Redis',
      adminEmail: 'Admin Email'
    },
    status: {
      testing: 'Testing...',
      success: 'Connection Successful',
      testConnection: 'Test Connection',
      installing: 'Installing...',
      completeInstallation: 'Complete Installation',
      completed: 'Installation completed!',
      redirecting: 'Redirecting to login page...',
      restarting: 'Service is restarting, please wait...',
      timeout: 'Service restart is taking longer than expected. Please refresh the page manually.'
    }
  },

  // Common
}
