package service

import "strings"

// SmartWSUpstreamModelResolver follows the ingress transport for one proxy
// attempt. Only a direct passthrough socket skips ordinary account mapping.
// A large initial frame or OAuth plugin can move that socket to the HTTP
// bridge. Decide once without holding the frame for the life of the socket.
func (s *OpenAIGatewayService) SmartWSUpstreamModelResolver(account *Account, first []byte) func(string) string {
	if s.cfg != nil && s.cfg.Gateway.OpenAIWS.ModeRouterV2Enabled &&
		account.ResolveOpenAIResponsesWebSocketV2Mode(s.cfg.Gateway.OpenAIWS.IngressModeDefault) == OpenAIWSIngressModePassthrough &&
		!s.pluginManager.ShouldRouteOpenAIOAuth(account) && !s.shouldBridgeOpenAIWSPassthroughFirstMessage(account, first) {
		return strings.TrimSpace
	}
	return func(channelModel string) string {
		return normalizeOpenAIModelForUpstream(account, account.GetMappedModel(channelModel))
	}
}
