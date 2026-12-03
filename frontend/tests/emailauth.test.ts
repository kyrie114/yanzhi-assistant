import { describe, expect, it } from 'vitest';
import {
  parseEmailDispatchResult,
  parseMessageResult,
  parseRegisterResult,
} from '../src/api/types';
import { validEmail, validPassword } from '../src/lib/validate';

describe('email auth parsers and validators', () => {
  it('parses degraded registration payload when mail delivery fails', () => {
    const parsed = parseRegisterResult({
      id: 'u-1',
      email: 'd@example.edu.cn',
      name: '测试',
      role: '注册用户',
      email_verified: false,
      storage_bytes: 0,
      email_dispatched: false,
      message: '账号已创建，验证邮件未发出，请登录后重发',
    });
    expect(parsed.emailVerified).toBe(false);
    expect(parsed.emailDispatched).toBe(false);
    expect(parsed.message).toContain('验证邮件未发出');
  });

  it('parses email resend dispatch and generic message payloads', () => {
    const dispatch = parseEmailDispatchResult({
      already_verified: false,
      email_dispatched: true,
      message: '验证邮件已发送，请查收邮箱',
    });
    expect(dispatch).toEqual({
      alreadyVerified: false,
      emailDispatched: true,
      message: '验证邮件已发送，请查收邮箱',
    });

    const msg = parseMessageResult({
      message: '如果该邮箱已注册并完成验证，将收到重置邮件',
    });
    expect(msg.message).toBe('如果该邮箱已注册并完成验证，将收到重置邮件');
  });

  it('validates emails and password complexity consistently', () => {
    expect(validEmail('d@example.edu.cn')).toBe(true);
    expect(validEmail('not-an-email')).toBe(false);
    expect(validPassword('Abc123456')).toBe(true);
    expect(validPassword('short1a')).toBe(false);
    expect(validPassword('onlyletters')).toBe(false);
  });
});
