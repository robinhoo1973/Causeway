package dataplane

import (
	"context"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter/certificate"
	"github.com/sagernet/sing-box/adapter/endpoint"
	"github.com/sagernet/sing-box/adapter/inbound"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/adapter/service"
	"github.com/sagernet/sing-box/dns"
	"github.com/sagernet/sing-box/dns/transport"
	"github.com/sagernet/sing-box/protocol/block"
	"github.com/sagernet/sing-box/protocol/direct"
	"github.com/sagernet/sing-box/protocol/http"
	"github.com/sagernet/sing-box/protocol/hysteria2"
	"github.com/sagernet/sing-box/protocol/mixed"
	"github.com/sagernet/sing-box/protocol/shadowsocks"
	"github.com/sagernet/sing-box/protocol/socks"
	"github.com/sagernet/sing-box/protocol/trojan"
	"github.com/sagernet/sing-box/protocol/tuic"
	"github.com/sagernet/sing-box/protocol/tun"
	"github.com/sagernet/sing-box/protocol/vless"
	"github.com/sagernet/sing-box/protocol/vmess"
)

func Context() context.Context {
	inbounds := inbound.NewRegistry()
	tun.RegisterInbound(inbounds)
	mixed.RegisterInbound(inbounds)

	outbounds := outbound.NewRegistry()
	direct.RegisterOutbound(outbounds)
	block.RegisterOutbound(outbounds)
	trojan.RegisterOutbound(outbounds)
	vless.RegisterOutbound(outbounds)
	vmess.RegisterOutbound(outbounds)
	shadowsocks.RegisterOutbound(outbounds)
	hysteria2.RegisterOutbound(outbounds)
	tuic.RegisterOutbound(outbounds)
	socks.RegisterOutbound(outbounds)
	http.RegisterOutbound(outbounds)

	transports := dns.NewTransportRegistry()
	transport.RegisterUDP(transports)
	transport.RegisterTCP(transports)
	transport.RegisterTLS(transports)
	transport.RegisterHTTPS(transports)

	return box.Context(context.Background(),
		inbounds, outbounds,
		endpoint.NewRegistry(),
		transports,
		service.NewRegistry(),
		certificate.NewRegistry(),
	)
}
