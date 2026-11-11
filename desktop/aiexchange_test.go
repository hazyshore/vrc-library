package main

import (
	"strings"
	"testing"
)

func TestECBExchangeRates(t *testing.T) {
	const feed = `<gesmes:Envelope xmlns:gesmes="http://www.gesmes.org/xml/2002-08-01"
		xmlns="http://www.ecb.int/vocabulary/2002-08-01/eurofxref">
		<Cube><Cube time="2026-11-10">
			<Cube currency="USD" rate="1.1214"/>
			<Cube currency="JPY" rate="177.38"/>
			<Cube currency="CNY" rate="7.4801"/>
			<Cube currency="SGD" rate="1.4335"/>
			<Cube currency="GBP" rate="0.88"/>
		</Cube></Cube>
	</gesmes:Envelope>`
	rates := parseECBExchangeRates([]byte(feed))
	if rates == nil || rates.Date != "2026-11-10" || rates.Rates["EUR"] != 1 || rates.Rates["JPY"] != 177.38 ||
		rates.Rates["SGD"] != 1.4335 || rates.Rates["USD"] != 1.1214 || rates.Rates["CNY"] != 7.4801 {
		t.Fatalf("汇率表解析错误：%+v", rates)
	}
	if parseECBExchangeRates([]byte(strings.Replace(feed, `rate="1.4335"`, `rate="0"`, 1))) != nil {
		t.Fatal("无效汇率不应覆盖已有数据")
	}
}
