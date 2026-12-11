"use client";

import Link from "next/link";
import { useEffect, useState, type FormEvent } from "react";
import { AuthShell } from "@/components/auth/auth-shell";
import { Button } from "@/components/ui/button";
import { FormBanner } from "@/components/ui/form-banner";
import { PasswordInput } from "@/components/ui/password-input";
import { ApiError, api } from "@/lib/api/api-client";

export default function ResetPasswordPage() {
  const [token, setToken] = useState("");
  const [password, setPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [success, setSuccess] = useState(false);
  const [isSubmitting, setIsSubmitting] = useState(false);

  useEffect(() => {
    setToken(new URLSearchParams(window.location.search).get("token")?.trim() || "");
  }, []);

  async function submitReset(event: FormEvent) {
    event.preventDefault();
    setError(null);

    if (!token) {
      setError("This password reset link is missing or invalid.");
      return;
    }
    if (password.length < 8) {
      setError("Password must be at least 8 characters.");
      return;
    }
    if (!/[A-Za-z]/.test(password) || !/[0-9]/.test(password)) {
      setError("Password must contain a letter and a digit.");
      return;
    }
    if (password !== confirmPassword) {
      setError("Passwords do not match.");
      return;
    }

    setIsSubmitting(true);
    try {
      await api.resetPassword(token, password);
      setSuccess(true);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Something went wrong. Try again.");
    } finally {
      setIsSubmitting(false);
    }
  }

  return (
    <AuthShell
      eyebrow="Account recovery"
      title="Reset your password"
      subtitle="Choose a new password for your Ganji account."
      footer={
        <Link href="/login" className="font-medium text-gold-500 hover:text-gold-400 underline underline-offset-2">
          Back to log in
        </Link>
      }
    >
      {success ? (
        <FormBanner message="Password reset successfully. You can now log in with your new password." />
      ) : (
        <form onSubmit={submitReset} className="flex flex-col gap-5" noValidate>
          {error && <FormBanner message={error} />}
          <PasswordInput
            label="New password"
            name="password"
            autoComplete="new-password"
            required
            value={password}
            onChange={(event) => setPassword(event.target.value)}
          />
          <PasswordInput
            label="Confirm new password"
            name="confirm_password"
            autoComplete="new-password"
            required
            value={confirmPassword}
            onChange={(event) => setConfirmPassword(event.target.value)}
          />
          <Button type="submit" isLoading={isSubmitting} size="lg">
            Reset password
          </Button>
        </form>
      )}
    </AuthShell>
  );
}
