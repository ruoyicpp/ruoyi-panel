package main

// 读循环的接收缓冲：put 追加、bytes 取全量、reset 清空
// （WS 消息就是完整帧，缓冲主要为粘包兜底——agent 每条
// BinaryMessage 即一帧，这里仍按字节流处理保持协议一致）

type ringBuf struct {
	b []byte
}

func newRingBuf() *ringBuf { return &ringBuf{} }

func (r *ringBuf) put(p []byte) { r.b = append(r.b, p...) }

func (r *ringBuf) bytes() []byte { return r.b }

func (r *ringBuf) reset() { r.b = r.b[:0] }
