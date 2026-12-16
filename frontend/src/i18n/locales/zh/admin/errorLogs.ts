export default {
  ops: {
    failedToLoadErrorDetail: '加载错误详情失败',

    // Error Log
    errorLog: {
      timeId: '时间 / ID',
      commonErrors: {
        contextDeadlineExceeded: '请求超时',
        connectionRefused: '连接被拒绝',
        rateLimit: '触发限流'
      },
      time: '时间',
      type: '类型',
      context: '上下文',
      platform: '平台',
      model: '模型',
      group: '分组',
      user: '用户',
      userId: '用户 ID',
      apiKey: 'API Key',
      keyDeletedBadge: 'Key 已删除',
      account: '账号',
      accountId: '账号 ID',
      status: '状态码',
      message: '响应内容',
      ip: 'IP',
      latency: '请求时长',
      action: '操作',
      noErrors: '该窗口内暂无错误。',
      grp: 'GRP：',
      acc: 'ACC：',
      details: '详情',
      phase: '阶段',
      id: 'ID：',
      typeUpstream: '上游',
      typeRequest: '请求',
      typeAuth: '认证',
      typeAccountAuth: '账号认证',
      typeRouting: '路由',
      typeInternal: '内部',
      endpoint: '端点',
      requestType: '类型',
      requestTypeSync: '同步',
      requestTypeStream: '流式',
      requestTypeWs: 'WS'
    },

    // Error Details Modal
    errorDetails: {
      upstreamErrors: '上游错误',
      requestErrors: '请求错误',
      unresolved: '未解决',
      resolved: '已解决',
      viewErrors: '错误',
      viewExcluded: '排除项',
      statusCodeOther: '其他',
      owner: {
        provider: '服务商',
        client: '客户端',
        platform: '平台'
      },
      phase: {
        request: '请求',
        auth: '认证',
        account_auth: '账号认证',
        routing: '路由',
        upstream: '上游',
        network: '网络',
        internal: '内部'
      },
      total: '总计：',
      searchPlaceholder: '搜索 request_id / client_request_id / message'
    },

    // Error Detail Modal
    errorDetail: {
      title: '错误详情',
      titleWithId: '错误 #{id}',
      noErrorSelected: '未选择错误。',
      backToList: '返回列表',
      resolution: '已解决：',
      failedToUpdateResolvedStatus: '更新解决状态失败',
      classificationKeys: {
        phase: '阶段',
        owner: '归属方',
        source: '来源',
        resolvedAt: '解决时间',
        resolvedBy: '解决人'
      },
      source: {
        upstream_http: '上游 HTTP'
      },
      upstreamKeys: {
        status: '状态码',
        message: '消息',
        detail: '详情',
        upstreamErrors: '上游错误列表'
      },
      upstreamEvent: {
        account: '账号',
        status: '状态码',
        requestId: '请求ID'
      },
      responsePreview: {
        expand: '响应内容（点击展开）',
        collapse: '响应内容（点击收起）'
      },
      loading: '加载中…',
      requestId: '请求 ID',
      time: '时间',
      phase: '阶段',
      status: '状态码',
      upstreamStatus: '上游状态码',
      message: '消息',
      rootCause: '根因',
      diagnosticPayloads: '诊断载荷',
      payloads: {
        client: '客户端响应',
        upstream_message: '上游消息',
        upstream_detail: '上游详情',
        upstream_events: '上游事件'
      },
      reportedHeaders: {
        title: '身份上报请求头',
        hint: '本次请求转发时实际发给上游的身份请求头（由账号「请求头覆写」中的变量生成），可拿去与上游逐层对账。覆写值里混有固定文本时，固定文本以 … 代替、变量以「名称=值」显示，避免密钥进入日志。',
        copy: '复制',
        copied: '已复制'
      },
      basicInfo: '基本信息',
      platform: '平台',
      model: '模型',
      group: '分组',
      user: '用户',
      account: '账号',
      latency: '请求时长',
      businessLimited: '业务限制',
      requestPath: '请求路径',
      inboundEndpoint: '入站端点',
      upstreamEndpoint: '上游端点',
      requestedModel: '请求模型',
      upstreamModel: '上游模型',
      requestType: '请求类型',
      requestTypeUnknown: '未知',
      requestTypeSync: '同步',
      requestTypeStream: '流式',
      requestTypeWs: 'WebSocket',
      modelMapping: '模型映射',
      timings: '时序信息',
      auth: '认证',
      routing: '路由',
      upstream: '上游',
      response: '响应',
      classification: '错误分类',
      errorBody: '错误体',
      trimmed: '已截断',
      markResolved: '标记已解决',
      markUnresolved: '标记未解决',
      tabOverview: '概览',
      tabRequest: '请求详情',
      tabResponse: '响应详情',
      responseBody: '响应详情',
      compareA: '对比 A',
      compareB: '对比 B',
      suggestion: '处理建议',
      suggestUpstream: '⚠️ 上游服务不稳定，建议：检查上游账号状态 / 考虑切换账号',
      suggestRequest: '⚠️ 客户端请求错误，建议：联系客户修正请求参数 / 手动标记已解决',
      suggestAuth: '⚠️ 认证失败，建议：检查 API Key 是否有效 / 联系客户更新凭证',
      suggestPlatform: '🚨 平台错误，建议立即排查修复',
      suggestGeneric: '查看详情了解更多信息',
      apiKeyPrefix: 'Key 前缀',
      keyDeletedBadge: 'Key 已删除'
    }
  }
}
