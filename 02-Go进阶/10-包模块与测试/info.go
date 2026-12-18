// debug 小工具：用 runtime/debug 读取构建信息，单独放一个文件演示“包可以由多个文件组成”。
package main

import "runtime/debug"

// debugReadBuildInfo 返回当前可执行程序的构建信息。
func debugReadBuildInfo() (*debug.BuildInfo, bool) {
	return debug.ReadBuildInfo()
}
