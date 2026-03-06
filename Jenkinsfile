pipeline {
  agent any

  environment {
    AWS_REGION   = 'us-east-1'
    ECR_REGISTRY = '943418192494.dkr.ecr.us-east-1.amazonaws.com'
    ECR_REPO     = 'preto-proxy'
    ECS_CLUSTER  = 'preto-production'
    IMAGE_TAG    = "${BUILD_NUMBER}"
  }

  options {
    buildDiscarder(logRotator(numToKeepStr: '20'))
    timeout(time: 30, unit: 'MINUTES')
    ansiColor('xterm')
    timestamps()
  }

  stages {
    stage('Lint') {
      when { branch 'main' }
      steps {
        sh '''
          export PATH=$PATH:/usr/local/go/bin
          cd preto-proxy 2>/dev/null || true
          go vet ./...
          curl -sSfL https://raw.githubusercontent.com/golangci/golangci-lint/master/install.sh | \
            sh -s -- -b $(go env GOPATH)/bin v1.59.1 || true
          $(go env GOPATH)/bin/golangci-lint run ./... || true
        '''
      }
    }

    stage('Test') {
      when { branch 'main' }
      steps {
        sh '''
          export PATH=$PATH:/usr/local/go/bin
          cd preto-proxy 2>/dev/null || true
          go test -race -count=1 ./...
        '''
      }
    }

    stage('Build & Push ECR') {
      when { branch 'main' }
      steps {
        sh '''
          aws ecr get-login-password --region $AWS_REGION | \
            docker login --username AWS --password-stdin $ECR_REGISTRY

          docker build -t $ECR_REGISTRY/$ECR_REPO:$IMAGE_TAG .
          docker push $ECR_REGISTRY/$ECR_REPO:$IMAGE_TAG

          docker tag $ECR_REGISTRY/$ECR_REPO:$IMAGE_TAG $ECR_REGISTRY/$ECR_REPO:latest
          docker push $ECR_REGISTRY/$ECR_REPO:latest
        '''
      }
    }

    stage('Deploy ECS') {
      when { branch 'main' }
      steps {
        sh '''
          echo "Restarting preto-prod-proxy..."
          aws ecs update-service \
            --cluster $ECS_CLUSTER \
            --service preto-prod-proxy \
            --force-new-deployment \
            --region $AWS_REGION \
            --query 'service.serviceName' \
            --output text

          echo "Waiting for preto-prod-proxy to stabilize..."
          aws ecs wait services-stable \
            --cluster $ECS_CLUSTER \
            --services preto-prod-proxy \
            --region $AWS_REGION
        '''
      }
    }
  }

  post {
    success {
      echo "preto-proxy build #${BUILD_NUMBER} deployed successfully."
    }
    failure {
      echo "Build #${BUILD_NUMBER} failed. Check logs: ${BUILD_URL}console"
    }
    cleanup {
      sh 'docker image prune -f --filter "until=24h" || true'
    }
  }
}
