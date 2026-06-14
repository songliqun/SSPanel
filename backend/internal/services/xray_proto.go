package services

import (
	"fmt"
)

// NodeUserInfo 节点用户信息（用于 protobuf 编码，避免循环依赖）
type NodeUserInfo struct {
	Email    string
	Flow     string
	Protocol string
}

// NodeInboundInfo 节点入站信息（用于 AddInbound 请求构建）
type NodeInboundInfo struct {
	Tag            string
	Name           string
	Protocol       string // vless, vmess, trojan, shadowsocks
	Address        string
	Port           int
	Transport      string // tcp, ws, h2, grpc
	Path           string
	Host           string
	TLS            bool
	SNI            string
	StreamSecurity string // tls, reality
}

// Xray gRPC API 消息定义 (app/proxyman/command/command.proto)
// 手动匹配 Xray protobuf wire format，不依赖 xray-core
//
// HandlerService 方法路径:
//   ListInbounds:   xray.app.proxyman.command.HandlerService/ListInbounds
//   GetUserTraffic: xray.app.proxyman.command.HandlerService/GetUserTraffic
//   GetAllUserTraffic: xray.app.proxyman.command.HandlerService/GetAllUserTraffic
//   ResetUserTraffic:  xray.app.proxyman.command.HandlerService/ResetUserTraffic
//
// StatsService 方法路径:
//   GetStats:     xray.app.stats.command.StatsService/GetStats
//   QueryStats:   xray.app.stats.command.StatsService/QueryStats

// ==================== 原始 protobuf 解析 ====================

// parseVarint 解析 protobuf varint (无符号整数)
func parseVarint(data []byte) (uint64, int) {
	var result uint64
	var shift uint
	for i := 0; i < len(data); i++ {
		b := data[i]
		result |= uint64(b&0x7F) << shift
		if b&0x80 == 0 {
			return result, i + 1
		}
		shift += 7
	}
	return result, len(data)
}

// parseInboundList 解析 ListInboundResponse 原始 bytes
//
//	message ListInboundResponse {
//		repeated InboundBinding inbounds = 1;
//	}
//	message InboundBinding {
//		string tag = 1;
//		...
//	}
func parseInboundList(data []byte) ([]string, error) {
	var tags []string
	for len(data) > 0 {
		tagNum, n := parseVarint(data)
		if n == 0 {
			break
		}
		data = data[n:]
		fieldNum := (tagNum >> 3) & 0x0F
		wireType := tagNum & 0x07

		// field 1 = repeated InboundBinding, wire type 2 = length-delimited
		if fieldNum != 1 || wireType != 2 {
			if wireType == 0 {
				_, m := parseVarint(data)
				data = data[m:]
			} else if wireType == 2 {
				length, m := parseVarint(data)
				data = data[m:]
				if uint64(len(data)) >= length {
					data = data[length:]
				} else {
					break
				}
			} else {
				break
			}
			continue
		}

		// 解析长度分隔的 InboundBinding
		length, n := parseVarint(data)
		data = data[n:]
		if uint64(len(data)) < length {
			break
		}
		binding := data[:length]
		data = data[length:]

		// 解析 InboundBinding 中的 tag 字段 (field 1, wire type 2)
		for len(binding) > 0 {
			tagNum, m := parseVarint(binding)
			if m == 0 {
				break
			}
			binding = binding[m:]
			fieldNum := (tagNum >> 3) & 0x0F
			wireType := tagNum & 0x07

			if fieldNum == 1 && wireType == 2 {
				// tag 字段
				strLen, m := parseVarint(binding)
				binding = binding[m:]
				if uint64(len(binding)) >= strLen {
					tags = append(tags, string(binding[:strLen]))
				}
				break
			} else if wireType == 0 {
				_, m := parseVarint(binding)
				binding = binding[m:]
			} else if wireType == 2 {
				strLen, m := parseVarint(binding)
				binding = binding[m:]
				if uint64(len(binding)) >= strLen {
					binding = binding[strLen:]
				}
			} else {
				break
			}
		}
	}
	return tags, nil
}

// parseUserTrafficList 解析 GetUserResponse 原始 bytes
//
//	message GetUserResponse {
//		repeated UserTraffic users = 1;
//	}
//	message UserTraffic {
//		string email = 1;
//		int64 up = 2;
//		int64 down = 3;
//		bool is_delete = 4;
//	}
func parseUserTrafficList(data []byte) ([]*UserTraffic, error) {
	var users []*UserTraffic
	for len(data) > 0 {
		tagNum, n := parseVarint(data)
		if n == 0 {
			break
		}
		data = data[n:]
		fieldNum := (tagNum >> 3) & 0x0F
		wireType := tagNum & 0x07

		// field 1 = repeated UserTraffic, wire type 2
		if fieldNum != 1 || wireType != 2 {
			data = skipField(data, wireType)
			continue
		}

		length, n := parseVarint(data)
		data = data[n:]
		if uint64(len(data)) < length {
			break
		}
		userData := data[:length]
		data = data[length:]

		user, err := parseUserTraffic(userData)
		if err != nil {
			continue
		}
		users = append(users, user)
	}
	return users, nil
}

// parseUserTraffic 解析单个 UserTraffic message
func parseUserTraffic(data []byte) (*UserTraffic, error) {
	var user UserTraffic
	for len(data) > 0 {
		tagNum, n := parseVarint(data)
		if n == 0 {
			break
		}
		data = data[n:]
		fieldNum := (tagNum >> 3) & 0x0F
		wireType := tagNum & 0x07

		switch fieldNum {
		case 1: // email (string, wire type 2)
			if wireType == 2 {
				strLen, m := parseVarint(data)
				data = data[m:]
				if uint64(len(data)) >= strLen {
					user.Email = string(data[:strLen])
					data = data[strLen:]
				}
			}
		case 2: // up (int64, wire type 0)
			if wireType == 0 {
				val, m := parseVarint(data)
				data = data[m:]
				user.Up = int64(val)
			}
		case 3: // down (int64, wire type 0)
			if wireType == 0 {
				val, m := parseVarint(data)
				data = data[m:]
				user.Down = int64(val)
			}
		case 4: // is_delete (bool, wire type 0)
			if wireType == 0 {
				_, m := parseVarint(data)
				data = data[m:]
			}
		default:
			if wireType == 0 {
				_, m := parseVarint(data)
				data = data[m:]
			} else if wireType == 2 {
				strLen, m := parseVarint(data)
				data = data[m:]
				if uint64(len(data)) >= strLen {
					data = data[strLen:]
				}
			} else {
				break
			}
		}
	}
	return &user, nil
}

// parseStatList 解析 GetStatsResponse 原始 bytes
//
//	message GetStatsResponse {
//		repeated StatCounter stats = 1;
//	}
//	message StatCounter {
//		string name = 1;
//		int64 value = 2;
//	}
func parseStatList(data []byte) ([]*StatItem, error) {
	var stats []*StatItem
	for len(data) > 0 {
		tagNum, n := parseVarint(data)
		if n == 0 {
			break
		}
		data = data[n:]
		fieldNum := (tagNum >> 3) & 0x0F
		wireType := tagNum & 0x07

		// field 1 = repeated StatCounter, wire type 2
		if fieldNum != 1 || wireType != 2 {
			data = skipField(data, wireType)
			continue
		}

		length, n := parseVarint(data)
		data = data[n:]
		if uint64(len(data)) < length {
			break
		}
		statData := data[:length]
		data = data[length:]

		stat, err := parseStatItem(statData)
		if err != nil {
			continue
		}
		stats = append(stats, stat)
	}
	return stats, nil
}

// parseStatItem 解析单个 StatCounter message
func parseStatItem(data []byte) (*StatItem, error) {
	var item StatItem
	for len(data) > 0 {
		tagNum, n := parseVarint(data)
		if n == 0 {
			break
		}
		data = data[n:]
		fieldNum := (tagNum >> 3) & 0x0F
		wireType := tagNum & 0x07

		switch fieldNum {
		case 1: // name (string, wire type 2)
			if wireType == 2 {
				strLen, m := parseVarint(data)
				data = data[m:]
				if uint64(len(data)) >= strLen {
					item.Name = string(data[:strLen])
					data = data[strLen:]
				}
			}
		case 2: // value (int64, wire type 0)
			if wireType == 0 {
				val, m := parseVarint(data)
				data = data[m:]
				item.Value = int64(val)
			}
		default:
			if wireType == 0 {
				_, m := parseVarint(data)
				data = data[m:]
			} else if wireType == 2 {
				strLen, m := parseVarint(data)
				data = data[m:]
				if uint64(len(data)) >= strLen {
					data = data[strLen:]
				}
			} else {
				break
			}
		}
	}
	return &item, nil
}

// skipField 跳过未知字段
func skipField(data []byte, wireType uint64) []byte {
	if wireType == 0 {
		_, n := parseVarint(data)
		return data[n:]
	} else if wireType == 2 {
		length, n := parseVarint(data)
		data = data[n:]
		if uint64(len(data)) >= length {
			return data[length:]
		}
	}
	return data
}

// ==================== AlterInbound 请求编码 ====================
// 手动编码 Xray protobuf 消息用于 AlterInbound (AddUser / RemoveUser)
//
// 消息层次:
//   AlterInboundRequest { tag, operation: TypedMessage { type, value } }
//     AddUserOperation { user: User { level, email, account: TypedMessage } }
//     RemoveUserOperation { email }

// encodeStringField 编码 protobuf string 字段 (wire type 2)
func encodeStringField(fieldNum int, value string) []byte {
	if value == "" {
		return nil
	}
	tag := (fieldNum << 3) | 2
	buf := appendVarint(nil, tag)
	buf = appendVarint(buf, len(value))
	buf = append(buf, value...)
	return buf
}

// encodeBytesField 编码 protobuf bytes 字段 (wire type 2)
func encodeBytesField(fieldNum int, value []byte) []byte {
	if len(value) == 0 {
		return nil
	}
	tag := (fieldNum << 3) | 2
	buf := appendVarint(nil, tag)
	buf = appendVarint(buf, len(value))
	buf = append(buf, value...)
	return buf
}

// encodeUint32Field 编码 protobuf uint32 字段 (wire type 0)
func encodeUint32Field(fieldNum int, value uint32) []byte {
	tag := (fieldNum << 3) | 0
	buf := appendVarint(nil, tag)
	buf = appendVarintU(buf, uint64(value))
	return buf
}

// encodeTypedMessage 编码 TypedMessage { type, value }
// Xray 使用裸 proto 名 (如 xray.app.proxyman.ReceiverConfig)，不是 type.googleapis.com/ 前缀
func encodeTypedMessage(protoName string, value []byte) []byte {
	var buf []byte
	buf = append(buf, encodeStringField(1, protoName)...)
	buf = append(buf, encodeBytesField(2, value)...)
	return buf
}

// encodeVlessAccount 编码 VLESS Account { id, flow, encryption }
func encodeVlessAccount(id, flow, encryption string) []byte {
	var buf []byte
	buf = append(buf, encodeStringField(1, id)...)
	if flow != "" {
		buf = append(buf, encodeStringField(2, flow)...)
	}
	if encryption != "" {
		buf = append(buf, encodeStringField(3, encryption)...)
	}
	return buf
}

// encodeVmessAccount 编码 VMESS Account { id }
func encodeVmessAccount(id string) []byte {
	return encodeStringField(1, id)
}

// encodeTrojanAccount 编码 Trojan Account { password }
func encodeTrojanAccount(password string) []byte {
	return encodeStringField(1, password)
}

// encodeShadowsocksAccount 编码 Shadowsocks Account { password, cipher_type=0 }
func encodeShadowsocksAccount(password string) []byte {
	var buf []byte
	buf = append(buf, encodeStringField(1, password)...)
	// cipher_type field 2, default 0 (AES-256-GCM) — 省略默认值
	return buf
}

// encodeUser 编码 User { level, email, account: TypedMessage }
func encodeUser(level uint32, email string, accountBytes []byte, accountTypeURL string) []byte {
	var result []byte
	result = append(result, encodeUint32Field(1, level)...)
	result = append(result, encodeStringField(2, email)...)
	if len(accountBytes) > 0 {
		typed := encodeTypedMessage(accountTypeURL, accountBytes)
		result = append(result, encodeBytesField(3, typed)...)
	}
	return result
}

// encodeAddUserOperation 编码 AddUserOperation { user }
func encodeAddUserOperation(userBytes []byte) []byte {
	return encodeBytesField(1, userBytes)
}

// encodeRemoveUserOperation 编码 RemoveUserOperation { email }
func encodeRemoveUserOperation(email string) []byte {
	return encodeStringField(1, email)
}

// encodeAlterInboundRequest 编码 AlterInboundRequest { tag, operation: TypedMessage }
func encodeAlterInboundRequest(tag string, operationTypeURL string, operationBytes []byte) []byte {
	var buf []byte
	buf = append(buf, encodeStringField(1, tag)...)
	typed := encodeTypedMessage(operationTypeURL, operationBytes)
	buf = append(buf, encodeBytesField(2, typed)...)
	return buf
}

// BuildAddUserRequest 构建 AlterInbound 添加用户的请求 body
func BuildAddUserRequest(inboundTag string, info NodeUserInfo) []byte {
	// 根据协议构建 account
	var accountBytes []byte
	var accountTypeURL string

	protocol := info.Protocol
	if protocol == "" {
		protocol = "vless"
	}

	switch protocol {
	case "vless":
		accountBytes = encodeVlessAccount(info.Email, info.Flow, "none")
		accountTypeURL = "xray.proxy.vless.Account"
	case "vmess":
		accountBytes = encodeVmessAccount(info.Email)
		accountTypeURL = "xray.proxy.vmess.Account"
	case "trojan":
		accountBytes = encodeTrojanAccount(info.Email)
		accountTypeURL = "xray.proxy.trojan.Account"
	case "shadowsocks":
		accountBytes = encodeShadowsocksAccount(info.Email)
		accountTypeURL = "xray.proxy.shadowsocks.Account"
	default:
		accountBytes = encodeVlessAccount(info.Email, info.Flow, "none")
		accountTypeURL = "xray.proxy.vless.Account"
	}

	// User { level=0, email, account }
	userBytes := encodeUser(0, info.Email, accountBytes, accountTypeURL)

	// AddUserOperation { user }
	opBytes := encodeAddUserOperation(userBytes)

	// AlterInboundRequest { tag, operation: TypedMessage("AddUserOperation", opBytes) }
	return encodeAlterInboundRequest(inboundTag,
		"xray.app.proxyman.command.AddUserOperation",
		opBytes)
}

// BuildRemoveUserRequest 构建 AlterInbound 删除用户的请求 body
func BuildRemoveUserRequest(inboundTag string, email string) []byte {
	// RemoveUserOperation { email }
	opBytes := encodeRemoveUserOperation(email)

	// AlterInboundRequest { tag, operation: TypedMessage("RemoveUserOperation", opBytes) }
	return encodeAlterInboundRequest(inboundTag,
		"xray.app.proxyman.command.RemoveUserOperation",
		opBytes)
}

// ==================== AddInbound / RemoveInbound 请求编码 ====================
//
// AddInboundRequest { inbound: InboundHandlerConfig }
//   InboundHandlerConfig { tag, receiver_settings: TypedMessage, proxy_settings: TypedMessage }
//   ReceiverConfig { port_list, listen, stream_settings, receive_original_destination, sniffing_settings }
//   StreamConfig { network, security, tls_settings, quic_settings, tcp_settings, kcp_settings, ws_settings, http_settings, grpc_settings }
//   ProxyConfig: varies by protocol (VLESS/VMESS/Trojan/SS)

// BuildRemoveInboundRequest 构建 RemoveInbound 请求 { tag }
func BuildRemoveInboundRequest(tag string) []byte {
	return encodeStringField(1, tag)
}

// BuildAddInboundRequest 构建 AddInbound 请求 { inbound: InboundHandlerConfig }
// 根据节点信息构建完整的 InboundHandlerConfig protobuf
func BuildAddInboundRequest(node NodeInboundInfo) []byte {
	// 1. 构建 ReceiverConfig
	receiverBytes := buildReceiverConfig(node)
	receiverTyped := encodeTypedMessage("xray.app.proxyman.ReceiverConfig", receiverBytes)

	// 2. 构建 ProxyConfig — 使用正确的 proto package 路径
	var proxyBytes []byte
	var proxyTypeURL string
	switch node.Protocol {
	case "vless":
		proxyBytes = buildVlessProxyConfig()
		proxyTypeURL = "xray.proxy.vless.inbound.Config"
	case "vmess":
		proxyBytes = buildVmessProxyConfig()
		proxyTypeURL = "xray.proxy.vmess.inbound.Config"
	case "trojan":
		proxyBytes = buildTrojanProxyConfig()
		proxyTypeURL = "xray.proxy.trojan.ServerConfig"
	case "shadowsocks":
		proxyBytes = buildShadowsocksProxyConfig()
		proxyTypeURL = "xray.proxy.shadowsocks.ServerConfig"
	default:
		proxyBytes = buildVlessProxyConfig()
		proxyTypeURL = "xray.proxy.vless.inbound.Config"
	}
	proxyTyped := encodeTypedMessage(proxyTypeURL, proxyBytes)

	// 3. 构建 InboundHandlerConfig { tag, receiver_settings, proxy_settings }
	var inbound []byte
	inbound = append(inbound, encodeStringField(1, node.Tag)...)
	inbound = append(inbound, encodeBytesField(2, receiverTyped)...)
	inbound = append(inbound, encodeBytesField(3, proxyTyped)...)

	// 4. 构建 AddInboundRequest { inbound }
	return encodeBytesField(1, inbound)
}

// buildReceiverConfig 构建 ReceiverConfig protobuf
// ReceiverConfig { port_list=1, listen=2, stream_settings=3, receive_original_destination=4, sniffing_settings=6 }
func buildReceiverConfig(node NodeInboundInfo) []byte {
	var buf []byte

	// field 1: port_list (PortList { range: [PortRange { from, to }] })
	portList := buildPortList(node.Port)
	buf = append(buf, encodeBytesField(1, portList)...)

	// field 2: listen (IPOrDomain) — 默认 0.0.0.0
	if node.Address != "" {
		ipOrDomain := buildIPOrDomain(node.Address)
		buf = append(buf, encodeBytesField(2, ipOrDomain)...)
	} else {
		// 默认监听所有接口 (0.0.0.0)
		ipOrDomain := buildIPOrDomain("0.0.0.0")
		buf = append(buf, encodeBytesField(2, ipOrDomain)...)
	}

	// field 3: stream_settings (StreamConfig — raw message, NOT TypedMessage)
	// 当有传输层配置（ws/grpc/TLS）或有 transport 且需要特殊设置时才发送
	shouldSendStream := node.TLS || node.SNI != "" || node.StreamSecurity != "" || needsTransportSettings(node)
	if node.Transport != "" && !shouldSendStream {
		// 有 transport 但不需要特殊配置：只设置 protocol_name
		streamConfig := buildMinimalStreamConfig(node)
		buf = append(buf, encodeBytesField(3, streamConfig)...)
	} else if shouldSendStream {
		streamConfig := buildStreamConfig(node)
		buf = append(buf, encodeBytesField(3, streamConfig)...)
	}

	// field 4: receive_original_destination (bool)
	buf = append(buf, []byte{0x20, 0x01}...) // field 4, wire type 0, value = true

	// field 6: sniffing_settings (SniffingConfig)
	sniffingConfig := buildSniffingConfig()
	buf = append(buf, encodeBytesField(6, sniffingConfig)...)

	return buf
}

// buildIPOrDomain 构建 IPOrDomain protobuf message
//
//	message IPOrDomain {
//	  bytes ip = 1;          // IPv4 (4 bytes) or IPv6 (16 bytes)
//	  string domain = 2;     // hostname
//	}
func buildIPOrDomain(addr string) []byte {
	// 尝试解析为 IPv4 地址 → 用 field 1 (bytes, wire type 2)
	if ip := parseIPv4(addr); ip != nil {
		return encodeBytesField(1, ip)
	}
	// 当作域名处理
	return encodeStringField(2, addr)
}

// parseIPv4 尝试解析 IPv4 地址，成功返回 4 字节，失败返回 nil
func parseIPv4(s string) []byte {
	a, b, c, d := uint8(0), uint8(0), uint8(0), uint8(0)
	n, _ := fmt.Sscanf(s, "%d.%d.%d.%d", &a, &b, &c, &d)
	if n == 4 && a <= 255 && b <= 255 && c <= 255 && d <= 255 {
		return []byte{a, b, c, d}
	}
	return nil
}

// buildPortList 构建 PortList { range: [PortRange { from, to }] }
func buildPortList(port int) []byte {
	var buf []byte
	// PortRange { from=1, to=2 }
	portRange := make([]byte, 0, 10)
	portRange = append(portRange, encodeUint32Field(1, uint32(port))...)
	portRange = append(portRange, encodeUint32Field(2, uint32(port))...)
	// PortList { range=1: [PortRange] }
	buf = append(buf, encodeBytesField(1, portRange)...)
	return buf
}

// buildSniffingConfig 构建 SniffingConfig
func buildSniffingConfig() []byte {
	var buf []byte
	// enabled = true
	buf = append(buf, []byte{0x08, 0x01}...)
	// metadata_only = true (field 4)
	buf = append(buf, []byte{0x20, 0x01}...)
	return buf
}

// buildMinimalStreamConfig 构建最小 StreamConfig — 仅 protocol_name，无 transport_settings
func buildMinimalStreamConfig(node NodeInboundInfo) []byte {
	if node.Transport == "" {
		return []byte{}
	}
	return encodeStringField(5, node.Transport)
}

// buildStreamConfig 构建 StreamConfig protobuf (Xray 新格式)
//
//	message StreamConfig {
//	  repeated TransportConfig transport_settings = 2;
//	  string security_type = 3;
//	  repeated TypedMessage security_settings = 4;
//	  string protocol_name = 5;
//	}
//	message TransportConfig {
//	  TypedMessage settings = 2;
//	  string protocol_name = 3;
//	}
func buildStreamConfig(node NodeInboundInfo) []byte {
	var buf []byte

	// field 5: protocol_name (string) — 传输层协议: tcp, ws, h2, grpc
	if node.Transport != "" {
		buf = append(buf, encodeStringField(5, node.Transport)...)
	}

	// field 2: transport_settings (repeated TransportConfig)
	if node.Transport != "" && needsTransportSettings(node) {
		settingsBytes := buildTransportSettingsPayload(node)
		typeURL := transportTypeURL(node.Transport)
		typed := encodeTypedMessage(typeURL, settingsBytes)
		transportCfg := encodeBytesField(2, typed)
		transportCfg = append(transportCfg, encodeStringField(3, node.Transport)...)
		buf = append(buf, encodeBytesField(2, transportCfg)...)
	}

	// field 3: security_type (string) — "tls" or "reality"
	if node.TLS || node.StreamSecurity == "tls" || node.StreamSecurity == "reality" {
		sec := "tls"
		if node.StreamSecurity == "reality" {
			sec = "reality"
		}
		buf = append(buf, encodeStringField(3, sec)...)
	}

	// field 4: security_settings (repeated TypedMessage)
	if node.TLS || node.StreamSecurity == "tls" {
		tlsSettings := buildTLSConfig(node)
		tlsTyped := encodeTypedMessage("xray.transport.internet.tls.Config", tlsSettings)
		buf = append(buf, encodeBytesField(4, tlsTyped)...)
	} else if node.StreamSecurity == "reality" {
		realitySettings := buildRealityConfig(node)
		realityTyped := encodeTypedMessage("xray.transport.internet.reality.Config", realitySettings)
		buf = append(buf, encodeBytesField(4, realityTyped)...)
	}

	return buf
}

// needsTransportSettings 判断是否需要 transport_settings — tcp 无特殊配置时不需要
func needsTransportSettings(node NodeInboundInfo) bool {
	switch node.Transport {
	case "ws":
		return node.Path != "" || node.Host != ""
	case "h2":
		return true
	case "grpc":
		return true
	case "tcp":
		return node.Host != ""
	default:
		return false
	}
}

// transportTypeURL 返回传输协议的 TypedMessage type URL
func transportTypeURL(transport string) string {
	switch transport {
	case "tcp":
		return "xray.transport.internet.tcp.Config"
	case "ws":
		return "xray.transport.internet.websocket.Config"
	case "h2":
		return "xray.transport.internet.http.Config"
	case "grpc":
		return "xray.transport.internet.grpc.Config"
	default:
		return "xray.transport.internet.tcp.Config"
	}
}

// buildTransportSettingsPayload 构建传输协议的 settings 原始 bytes（不含 TypedMessage 包装）
func buildTransportSettingsPayload(node NodeInboundInfo) []byte {
	switch node.Transport {
	case "tcp":
		return buildTCPSettings(node)
	case "ws":
		return buildWebSocketSettings(node)
	case "h2":
		return buildHTTPSettings(node)
	case "grpc":
		return buildGRPCSettings()
	default:
		return []byte{}
	}
}

// buildTLSConfig 构建 TLS Config protobuf
//	message TLSConfig { repeated Certificate certificate = 2; string server_name = 3; ... }
func buildTLSConfig(node NodeInboundInfo) []byte {
	var buf []byte
	if node.SNI != "" {
		buf = append(buf, encodeStringField(3, node.SNI)...)
	}
	return buf
}

// buildRealityConfig 构建 REALITY Config protobuf
func buildRealityConfig(node NodeInboundInfo) []byte {
	var buf []byte
	if node.SNI != "" {
		buf = append(buf, encodeStringField(2, node.SNI)...)
	}
	return buf
}

// buildTCPSettings 构建 TCP 传输设置
func buildTCPSettings(node NodeInboundInfo) []byte {
	var buf []byte
	if node.Host != "" {
		// HTTP 伪装: 设置 Host header
		hostVal := encodeStringField(1, node.Host)
		buf = append(buf, encodeBytesField(2, hostVal)...)
	}
	return buf
}

// buildWebSocketSettings 构建 WebSocket 传输设置
//	message Config { string path = 1; MessageHeader headers = 2; ... }
func buildWebSocketSettings(node NodeInboundInfo) []byte {
	var buf []byte
	if node.Path != "" {
		buf = append(buf, encodeStringField(1, node.Path)...)
	}
	if node.Host != "" {
		headerMsg := encodeBytesField(1, encodeStringField(1, node.Host))
		buf = append(buf, encodeBytesField(2, headerMsg)...)
	}
	return buf
}

// buildHTTPSettings 构建 HTTP/H2 传输设置
//	message Config { repeated string host = 1; repeated string path = 2; ... }
func buildHTTPSettings(node NodeInboundInfo) []byte {
	var buf []byte
	if node.Host != "" {
		buf = append(buf, encodeStringField(1, node.Host)...)
	}
	if node.Path != "" {
		buf = append(buf, encodeStringField(2, node.Path)...)
	}
	return buf
}

// buildGRPCSettings 构建 gRPC 传输设置
//	message Config { string service_name = 1; ... }
func buildGRPCSettings() []byte {
	return []byte{}
}

// buildVlessProxyConfig 构建 VLESS Inbound Config
// message Config { repeated User users = 1; repeated Fallback fallbacks = 2; string decryption = 3; ... }
func buildVlessProxyConfig() []byte {
	// field 3: decryption = "none"
	return encodeStringField(3, "none")
}

// buildVmessProxyConfig 构建 VMESS ServerConfig
// VMESS Config { clients: [] }
func buildVmessProxyConfig() []byte {
	// 空的 clients 数组，用户通过 AlterInbound 添加
	return []byte{}
}

// buildTrojanProxyConfig 构建 Trojan ServerConfig
// message ServerConfig { repeated User users = 1; repeated Fallback fallbacks = 2; }
func buildTrojanProxyConfig() []byte {
	// 空 users，用户通过 AlterInbound 添加
	return []byte{}
}

// buildShadowsocksProxyConfig 构建 SS ServerConfig
// message ServerConfig { repeated User users = 1; repeated Network network = 2; }
func buildShadowsocksProxyConfig() []byte {
	// 空 users，用户通过 AlterInbound 添加
	return []byte{}
}
