package main

import (
	"context"
	"errors"
	"log"
	"net"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// Bộ trả lời DNS nhỏ cho phần chặn website: Windows hỏi nó về mọi tên con của một tên bị chặn (luật NRPT, xem
// osChanTenCon) và luôn nhận 127.0.0.1. Nó không phân giải gì cho ai: tên không bị chặn thì từ chối.

// dnsTTL: Windows nhớ câu trả lời bấy nhiêu giây. Ngắn để gỡ chặn ở quầy là khách vào lại được ngay.
const dnsTTL = 30

// serveDNS mở bộ trả lời tại addr; false nếu cổng đang bận.
func (w *webBlocker) serveDNS(ctx context.Context, addr string) bool {
	pc, err := net.ListenPacket("udp4", addr)
	if err != nil {
		log.Printf("[chặn web] không mở được cổng DNS %s, tên con sẽ không bị chặn: %v", addr, err)
		return false
	}
	go func() {
		<-ctx.Done()
		pc.Close()
	}()
	go w.traLoiDNS(pc)
	return true
}

func (w *webBlocker) traLoiDNS(pc net.PacketConn) {
	defer ghiPanic("chặn web")
	buf := make([]byte, 1500)
	for {
		n, from, err := pc.ReadFrom(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			// Windows báo lỗi ở lượt ĐỌC khi câu trả lời trước tới một cổng đã đóng (WSAECONNRESET): đọc tiếp.
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if res := w.dnsReply(buf[:n]); res != nil {
			_, _ = pc.WriteTo(res, from)
		}
	}
}

// dnsReply dựng câu trả lời cho một câu hỏi; nil nếu gói không phải câu hỏi DNS đọc được.
//
// Tên bị chặn: bản ghi A là 127.0.0.1; loại khác (AAAA, HTTPS…) thì "có tên này nhưng không có bản ghi", để trình duyệt
// không đi đường IPv6 vòng qua phần chặn.
func (w *webBlocker) dnsReply(q []byte) []byte {
	var p dnsmessage.Parser
	h, err := p.Start(q)
	if err != nil || h.Response {
		return nil
	}
	cau, err := p.Question()
	if err != nil {
		return nil
	}
	dinhChan := w.biChan(cau.Name.String())
	rh := dnsmessage.Header{ID: h.ID, Response: true, OpCode: h.OpCode, RecursionDesired: h.RecursionDesired, RecursionAvailable: true}
	if !dinhChan {
		rh.RCode = dnsmessage.RCodeRefused
	}
	msg := dnsmessage.Message{Header: rh, Questions: []dnsmessage.Question{cau}}
	if dinhChan && cau.Type == dnsmessage.TypeA {
		msg.Answers = []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{Name: cau.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: dnsTTL},
			Body:   &dnsmessage.AResource{A: [4]byte{127, 0, 0, 1}},
		}}
	}
	out, err := msg.Pack()
	if err != nil {
		return nil
	}
	return out
}
