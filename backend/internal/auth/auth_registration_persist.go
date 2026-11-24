package auth

import (
	"errors"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// 注册落库：邀请码注册与普通注册的差别只在这里。
func (s *Service) persistRegisteredUser(user *model.User, verification *model.AuthVerification, verifiedCode *model.EmailVerificationCode, phone string, invitationHash string, now time.Time) error {
	// 邀请码注册在同一条事务里扣用量、建用户、记明细：并发兑换不会超发。
	if invitationHash != "" {
		verificationID, emailCodeID := "", ""
		if verification != nil {
			verificationID = verification.ID
			if verification.Email != "" {
				user.EmailVerifiedAt = &now
			}
			if phone != "" {
				user.PhoneVerifiedAt = &now
			}
		} else if verifiedCode != nil {
			emailCodeID = verifiedCode.ID
			user.EmailVerifiedAt = &now
		}
		if err := s.repo.CreateInvitedUser(user, invitationHash, verificationID, emailCodeID); err != nil {
			if errors.Is(err, repository.ErrInvitationInvalid) {
				return kernel.BadAuthRequest(err.Error())
			}
			if errors.Is(err, repository.ErrVerificationInvalid) {
				return invalidVerification()
			}
			return err
		}
		return nil
	}
	if verification != nil {
		if verification.Email != "" {
			user.EmailVerifiedAt = &now
		}
		if phone != "" {
			user.PhoneVerifiedAt = &now
		}
		if err := s.repo.CreateUserWithVerification(user, verification.ID); err != nil {
			if errors.Is(err, repository.ErrVerificationInvalid) {
				return invalidVerification()
			}
			return err
		}
	} else if verifiedCode != nil {
		user.EmailVerifiedAt = &now
		if err := s.repo.CreateUserWithEmailVerification(user, verifiedCode.ID, time.Now()); err != nil {
			return err
		}
	} else if err := s.repo.CreateRegisteredUser(user); err != nil {
		return err
	}
	return nil
}

// validateRegistrationEmail 校验注册邮箱：需要邮箱时不能为空，填了就必须在允许的域名内。
func (s *Service) validateRegistrationEmail(registration registrationSettingValue, email string) error {
	if registration.emailRequired() && email == "" {
		return kernel.BadAuthRequest("请输入邮箱")
	}
	if email == "" {
		return nil
	}
	return s.validateRegistrationEmailDomain(email)
}
