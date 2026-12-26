import unusedImports from 'eslint-plugin-unused-imports'
import tsPlugin from '@typescript-eslint/eslint-plugin'
import tsParser from '@typescript-eslint/parser'
import vueParser from 'vue-eslint-parser'
import vuePlugin from 'eslint-plugin-vue'

export default [
  {
    files: ['src/**/*.{js,ts,vue}'],
    languageOptions: {
      parser: vueParser,
      parserOptions: {
        parser: tsParser,
        ecmaVersion: 'latest',
        sourceType: 'module',
        extraFileExtensions: ['.vue'],
      },
    },
    plugins: {
      '@typescript-eslint': tsPlugin,
      'unused-imports': unusedImports,
      vue: vuePlugin,
    },
    rules: {
      '@typescript-eslint/no-unused-vars': 'off',
      '@typescript-eslint/no-explicit-any': 'warn',
      'vue/no-unused-vars': 'warn',
      'unused-imports/no-unused-imports': 'warn',
      'no-restricted-syntax': [
        'warn',
        {
          selector: 'Program > :not(ImportDeclaration):not(ExpressionStatement[directive]) ~ ImportDeclaration',
          message: 'Place imports before other statements.',
        },
      ],
    },
  },
]
