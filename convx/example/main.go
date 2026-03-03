package main

import (
	"fmt"
	"time"

	"gitlab.fx696.com/trade/kit/convx"
)

func main() {
	// String ↔ Number 互相转换
	n, _ := convx.ToInt64("42")
	fmt.Println("ToInt64(\"42\") =", n) // 42

	s, _ := convx.ToString(3.14)
	fmt.Println("ToString(3.14) =", s) // 3.14

	// Bool 布尔值转换
	b, _ := convx.ToBool("yes")
	fmt.Println("ToBool(\"yes\") =", b) // true

	// Duration 时间长度转换
	d, _ := convx.ToDuration("5s")
	fmt.Println("ToDuration(\"5s\") =", d) // 5s

	// Must 系列函数（失败时会发生 panic — 请仅在确信合法时使用）
	fmt.Println("MustFloat64(\"1.23\") =", convx.MustFloat64("1.23"))

	// Indirect: 解引用指针
	x := 100
	p := &x
	fmt.Println("Indirect(&100) =", convx.Indirect(p)) // 100

	// Nil 处理的安全性
	v, _ := convx.ToInt64(nil)
	fmt.Println("ToInt64(nil) =", v) // 0

	// 从纳秒数值转换为 Duration
	d2, _ := convx.ToDuration(int64(5 * time.Second))
	fmt.Println("ToDuration(5e9 ns) =", d2) // 5s
}
