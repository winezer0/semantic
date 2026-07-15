fn main() {
    // 告诉 Cargo 如果 build.rs 发生变化，则重新运行此构建脚本
    println!("cargo:rerun-if-changed=build.rs");
    
    // 这里可以添加其他构建逻辑，例如生成代码、链接 C 库等
    // 目前仅用于触发 rust-analyzer 的构建脚本执行机制
}
