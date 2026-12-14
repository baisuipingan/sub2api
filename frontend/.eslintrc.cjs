module.exports = {
  root: true,
  env: {
    browser: true,
    es2021: true,
    node: true,
  },
  parser: "vue-eslint-parser",
  parserOptions: {
    parser: "@typescript-eslint/parser",
    ecmaVersion: "latest",
    sourceType: "module",
    extraFileExtensions: [".vue"],
  },
  plugins: ["vue", "@typescript-eslint"],
  extends: [
    "eslint:recommended",
    "plugin:vue/vue3-essential",
    "plugin:@typescript-eslint/recommended",
  ],
  rules: {
    "no-constant-condition": "off",
    "no-mixed-spaces-and-tabs": "off",
    "no-useless-escape": "off",
    "no-unused-vars": "off",
    "@typescript-eslint/no-unused-vars": [
      "warn",
      { argsIgnorePattern: "^_", varsIgnorePattern: "^_" },
    ],
    "@typescript-eslint/ban-types": "off",
    "@typescript-eslint/ban-ts-comment": "off",
    "@typescript-eslint/no-explicit-any": "off",
    "vue/multi-word-component-names": "off",
    "vue/no-use-v-if-with-v-for": "off",
    // 渐进式架构防线：新代码应使用全局 useConfirm() 与公共 Select 组件
    "no-restricted-globals": [
      "warn",
      { name: "confirm", message: "请使用 useConfirm() 替代全局 confirm()" },
      { name: "prompt", message: "请使用 BaseDialog 替代原生 prompt()" },
      { name: "alert", message: "请使用 appStore.showError/showInfo 替代原生 alert()" },
    ],
    "no-restricted-syntax": [
      "warn",
      {
        selector: "CallExpression[callee.object.name='window'][callee.property.name='confirm']",
        message: "请使用 useConfirm() 替代 window.confirm()",
      },
      {
        selector: "CallExpression[callee.object.name='window'][callee.property.name='prompt']",
        message: "请使用 BaseDialog 替代 window.prompt()",
      },
    ],
    "vue/no-restricted-html-elements": [
      "warn",
      { element: "select", message: "请使用公共 Select 组件替代原生 <select>" },
    ],
  },
  overrides: [
    {
      // 严禁核心入口与 Store 反向依赖 @/api 或 @/stores 桶导出，防止首屏重新拖入管理端或工作台重依赖
      files: [
        "src/App.vue",
        "src/stores/*.ts",
        "src/components/layout/AppLayout.vue",
        "src/components/layout/AppSidebar.vue",
      ],
      rules: {
        "no-restricted-imports": [
          "error",
          {
            paths: [
              {
                name: "@/api",
                message: "核心入口与 Store 禁止导入 @/api 桶入口，请直接导入具体子模块（例如 @/api/auth）",
              },
              {
                name: "@/stores",
                message: "核心入口与布局禁止导入 @/stores 桶入口，请直接导入具体 Store 模块（例如 @/stores/app）",
              },
            ],
          },
        ],
      },
    },
  ],
};
